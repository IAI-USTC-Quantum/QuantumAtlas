package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/arxiv"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/config"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/ingest"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/mineru"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/objstore"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/openalex"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/openalexcorpus"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/paperassets"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/registry"

	"github.com/casbin/casbin/v2"
	"github.com/pocketbase/pocketbase/core"
)

// RegisterPapers wires the /api/papers/* endpoints.
//
// rawStore is the abstracted asset backend (LocalStore for cfg.RawDir
// or S3Store for QATLAS_S3_* on RustFS). Every PDF / markdown / image
// touched by these handlers flows through this interface — never
// directly via os.*, so the same routes work against either backend.
//
// catalog is the PostgreSQL-backed paper registry (registry.Store) that
// owns all collection-style metadata: aggregate stats, the needs-mineru
// queue, MinerU claim leases, and upload write-through. It degrades
// gracefully (ErrCatalogUnavailable) when PostgreSQL is unreachable — read
// endpoints report {available:false}; uploads still write the object
// and defer the catalog sync (X-Catalog-Sync: deferred).
//
// enforcer is the process-wide casbin enforcer used to gate endpoints by
// PAT scope: GET (stats / needs-mineru queue) requires papers:read,
// POST/DELETE require papers:write (which implies papers:read).
// Session-token callers bypass via the ScopeMaster short-circuit in
// pat.Allows.
//
// Compliance note: by default the server only serves collection
// metadata outbound. Endpoints that streamed PDF / image bytes
// (/share/*, GET /api/papers/{id}/resources, the whole /api/shares
// family) were removed in v0.9.0 — the default deployment holds papers
// for internal use but does not redistribute them. Contributors fetch
// PDFs from arxiv.org themselves (mineru-claim ships the arxiv URL +
// our reference sha256 so they can verify byte equality) and push
// MinerU output back via upload-mineru.
//
// Markdown distribution is opt-in: when the operator sets
// QATLAS_PAPER_ACCESS_ENABLED=true, GET /api/papers/{id}/markdown +
// /markdown/status are registered and gated by papers:read. The public
// instance (quantum-atlas.ai) keeps the switch off; self-hosters in a
// controlled audience can flip it on and accept the resulting
// derivative-work distribution obligation. See package docs and
// docs/about/license-and-attribution.md.
//
// Routing: we install three catch-all routes (GET / POST / DELETE) and
// dispatch on the trailing path segment(s) inside the handler. This is
// because arxiv_id can contain slashes for old-style ids and
// net/http's mux can't express "{prefix...}/{action}" cleanly.
// Special case: GET /api/papers/needs-mineru is path-only with no
// arxiv_id, dispatched first.
//
// GET dispatch order: reserved words (needs-mineru / stats / lookup) →
// qa_ surrogate ids (detail + on-demand images) → detail by external
// identifier (arXiv id old/new style with or without vN, or DOI — any
// path whose trailing segment is not a known asset action) → the
// asset-download handlers (only when the operator opted in via
// QATLAS_PAPER_ACCESS_ENABLED).
func RegisterPapers(
	se *core.ServeEvent,
	cfg *config.Config,
	rawStore objstore.Store,
	catalog *registry.Store,
	corpus *openalexcorpus.Store,
	enforcer *casbin.Enforcer,
	converter *mineru.Converter,
	ingester *ingest.Ingester,
	doiResolver *openalex.Resolver,
	arxivFetcher *arxiv.Fetcher,
) {
	registerV1MineruLeaseRoutes(se, cfg, rawStore, catalog, enforcer)
	RegisterPaperExternalSources(se, rawStore, catalog, enforcer)

	// Long-lived lazy write-through cache-aside orchestrator for the OpenAlex
	// corpus (ADR 0012). Constructed once and captured below so its singleflight
	// coalesces concurrent /lookup misses for the same ref across requests.
	corpusLoader := newCorpusMaterializer(corpus, doiResolver)
	var bibliographyCorpus *openalexcorpus.Store
	if contentAccessEnabled(cfg) {
		bibliographyCorpus = corpus
	}

	// Papers list (the "converted papers" page): GET /api/papers. The
	// bare path is registered separately — the {path...} catch-all below
	// matches sub-paths only, so this cannot shadow stats / needs-mineru /
	// lookup / detail.
	se.Router.GET("/api/papers", scopeGuard(enforcer, "papers", "read", func(re *core.RequestEvent) error {
		return papersListHandler(re, catalog, bibliographyCorpus)
	}))

	se.Router.GET("/api/papers/{path...}", scopeGuard(enforcer, "papers", "read", func(re *core.RequestEvent) error {
		raw := re.Request.PathValue("path")
		if raw == "needs-mineru" {
			return needsMineruHandler(re, catalog)
		}
		if raw == "stats" {
			return paperStatsHandler(re, catalog, contentAccessEnabled(cfg))
		}
		// Batch asset-status probe (same path-only special-case family
		// as stats / lookup): GET /api/papers/status/batch?ids=...
		if raw == "status/batch" {
			return paperStatusBatchHandler(re, catalog, rawStore, converter)
		}
		// Batch reference resolver (ADR 0007): GET /api/papers/lookup?ids=...
		// is a path-only special case (like stats / needs-mineru), resolving
		// namespaced kind:id refs against the local OpenAlex corpus.
		if raw == "lookup" {
			return paperLookupHandler(re, catalog, corpus, corpusLoader)
		}
		// Content access is resolved before legacy identity dispatch: explicit
		// source/revision/version pins may never be redirected to DOI twins.
		if handled, err := dispatchContentGET(re, cfg, rawStore, catalog, converter, raw); handled {
			return err
		}
		// Q1 block-comments originals surface (plan §12.2): every
		// /sources and /parses path, for any paper id form (qa_
		// surrogate or alias). Dispatched ahead of the qa_ / identifier
		// detail paths because those treat an unknown trailing segment
		// as an identifier.
		if handled, herr := dispatchBlockOriginalsGET(re, cfg, rawStore, catalog, raw); handled {
			return herr
		}
		// Bibliographic detail stays metadata-only; preserve upstream merged-ID
		// resolution without resurrecting the legacy ungated content branches.
		if strings.HasPrefix(raw, "qa_") && !strings.Contains(raw, "/") {
			return paperDetailHandler(re, canonicalReadCatalog{catalog}, raw, "", ingester, converter, bibliographyCorpus)
		}
		if handled, err := dispatchDetailByIdentifier(re, catalog, raw, ingester, converter, bibliographyCorpus); handled {
			return err
		}

		return re.JSON(http.StatusNotFound, map[string]string{
			"detail": fmt.Sprintf("no GET handler for /api/papers/%s", raw),
		})
	}))

	se.Router.POST("/api/papers/{path...}", scopeGuard(enforcer, "papers", "write", func(re *core.RequestEvent) error {
		raw := re.Request.PathValue("path")
		arxiv, action := splitPapersPath(raw)
		// Normalize DOI URL prefixes (https://doi.org/, doi:, etc.)
		// so the DOI-vs-arxiv dispatch below picks up pasted links.
		arxiv = normalizeIDForDispatch(arxiv)
		switch action {
		case "upload-pdf":
			if isDOICandidate(arxiv) {
				return uploadPDFByDOIHandler(re, cfg, rawStore, catalog, doiResolver, arxiv)
			}
			return uploadPDFHandler(re, cfg, rawStore, catalog, arxiv)
		case "upload-mineru":
			if isDOICandidate(arxiv) {
				return uploadMinerUByDOIHandler(re, cfg, rawStore, catalog, doiResolver, arxiv)
			}
			return uploadMinerUHandler(re, cfg, rawStore, catalog, arxiv)
		case actionMineruClaim, actionMineruLease:
			ttl, _ := strconv.Atoi(re.Request.URL.Query().Get("ttl_seconds"))
			if ttl <= 0 {
				ttl = registry.DefaultTTLSeconds
			}
			return mineruClaimHandler(re, cfg, rawStore, catalog, arxiv, ttl)
		}
		return re.JSON(http.StatusNotFound, map[string]string{
			"detail": fmt.Sprintf("no POST handler for /api/papers/%s", raw),
		})
	}))

	se.Router.DELETE("/api/papers/{path...}", scopeGuard(enforcer, "papers", "write", func(re *core.RequestEvent) error {
		raw := re.Request.PathValue("path")
		arxiv, claimID, ok := splitMineruClaimRelease(raw)
		if !ok {
			return re.JSON(http.StatusNotFound, map[string]string{
				"detail": fmt.Sprintf("no DELETE handler for /api/papers/%s", raw),
			})
		}
		return mineruClaimReleaseHandler(re, catalog, arxiv, claimID)
	}))
}

const (
	actionMineruClaim = "mineru-claim"
	actionMineruLease = "mineru-lease"
)

func registerV1MineruLeaseRoutes(
	se *core.ServeEvent,
	cfg *config.Config,
	rawStore objstore.Store,
	catalog *registry.Store,
	enforcer *casbin.Enforcer,
) {
	se.Router.POST("/api/v1/papers/{path...}", scopeGuard(enforcer, "papers", "write", func(re *core.RequestEvent) error {
		raw := re.Request.PathValue("path")
		arxiv, action := splitPapersPath(raw)
		arxiv = normalizeIDForDispatch(arxiv)
		if action != actionMineruLease {
			return re.JSON(http.StatusNotFound, map[string]string{
				"detail": fmt.Sprintf("no POST handler for /api/v1/papers/%s", raw),
			})
		}
		ttl, _ := strconv.Atoi(re.Request.URL.Query().Get("ttl_seconds"))
		if ttl <= 0 {
			ttl = registry.DefaultTTLSeconds
		}
		return mineruClaimHandler(re, cfg, rawStore, catalog, arxiv, ttl)
	}))

	se.Router.DELETE("/api/v1/papers/{path...}", scopeGuard(enforcer, "papers", "write", func(re *core.RequestEvent) error {
		raw := re.Request.PathValue("path")
		arxiv, claimID, ok := splitMineruLeaseRelease(raw, actionMineruLease)
		if !ok {
			return re.JSON(http.StatusNotFound, map[string]string{
				"detail": fmt.Sprintf("no DELETE handler for /api/v1/papers/%s", raw),
			})
		}
		return mineruClaimReleaseHandler(re, catalog, arxiv, claimID)
	}))
}

// splitPapersPath splits "<arxiv_id>/<action>" into the parts. arxiv_id
// may contain slashes (old-style ids), so we anchor on the last segment
// which must be one of the known action names.
func splitPapersPath(raw string) (arxivID, action string) {
	raw = strings.Trim(raw, "/")
	if raw == "" {
		return "", ""
	}
	idx := strings.LastIndex(raw, "/")
	if idx < 0 {
		return "", raw
	}
	return raw[:idx], raw[idx+1:]
}

// peelImagesZipAction rewrites the "<id>/images/zip" path parse into a
// single action: splitPapersPath anchors on the last slash, so it
// returns ("<id>/images", "zip") — glue the trailing "/images" back
// off the id and report action "images/zip". Anything else passes
// through unchanged.
func peelImagesZipAction(arxivID, action string) (string, string) {
	if action == "zip" && strings.HasSuffix(arxivID, "/images") {
		return strings.TrimSuffix(arxivID, "/images"), "images/zip"
	}
	return arxivID, action
}

// paperCatalog is the slice of *registry.Store the GET dispatcher's
// identifier-resolution paths need, factored out so tests can fake the
// catalog without a database (same pattern as search.Engine's minter
// and mineru.Scheduler's queueReader). *registry.Store satisfies it
// implicitly.
type paperCatalog interface {
	GetWithAssets(ctx context.Context, paperID string) (*registry.PaperDetail, bool, error)
	GetPaperIDByIdentity(ctx context.Context, scheme, id string) (string, bool, error)
	LatestArxivAssetVersion(ctx context.Context, bareArxiv string) (int, bool, error)
}

// isKnownGETAction reports whether the trailing path segment(s) of raw
// name one of the asset dispatcher's actions (markdown / pdf / images /
// images/zip / figures / the single-image .../images/<name> member / the
// .../markdown/status + .../pdf/status variants, or a bare status). It
// applies the same peeling the dispatcher does so the two can never
// disagree about what counts as an action.
func isKnownGETAction(raw string) bool {
	arxivPart, action := splitPapersPath(raw)
	arxivPart = normalizeIDForDispatch(arxivPart)
	if action == "status" {
		switch {
		case strings.HasSuffix(arxivPart, "/markdown"), strings.HasSuffix(arxivPart, "/pdf"), strings.HasSuffix(arxivPart, "/read"):
			return true // 2-segment status variant
		}
	}
	arxivPart, action = peelImagesZipAction(arxivPart, action)
	arxivPart, action = peelImagesMemberAction(arxivPart, action)
	switch action {
	case "markdown", "pdf", "read", "images", "images/zip", "figures", "status":
		return true
	}
	return isImagesMemberAction(action)
}

// dispatchDetailByIdentifier serves GET /api/papers/<identifier> for
// paths whose trailing segment is not a known asset action: the whole
// raw path (after DOI-URL-prefix normalization) is treated as a
// bibliographic identifier — an arXiv id (new or old style, bare or
// versioned) or a DOI. Known identifiers resolve through the registry
// (GetPaperIDByIdentity normalizes away version suffixes / DOI URL
// prefixes) and reuse paperDetailHandler; an identifier the server does
// not host answers 404 with a pointer at the batch lookup endpoint.
//
// Returns handled=false for paths that are not identifier-shaped
// (garbage, or an asset action) so the caller keeps its existing
// dispatch / generic 404. Detail uses only the registry and local corpus.
func dispatchDetailByIdentifier(
	re *core.RequestEvent,
	catalog paperCatalog,
	raw string,
	ingester *ingest.Ingester,
	converter *mineru.Converter,
	corpus *openalexcorpus.Store,
) (handled bool, err error) {
	if isKnownGETAction(raw) {
		return false, nil
	}
	ident := normalizeIDForDispatch(strings.Trim(raw, "/"))
	if ident == "" {
		return false, nil
	}
	scheme, id, requestedArxivID := "", "", ""
	if isDOICandidate(ident) {
		scheme, id = "doi", ident
	} else if parsed, perr := paperassets.Parse(ident); perr == nil && parsed.IsValid() {
		scheme, id = "arxiv", registry.NormalizeArxivID(ident)
		requestedArxivID = parsed.Canonical
	} else {
		return false, nil
	}
	paperID, found, lerr := catalog.GetPaperIDByIdentity(re.Request.Context(), scheme, id)
	if lerr != nil {
		// Catalog down: 503 rather than 404 — the identifier may well
		// be hosted (same convention as the qa_ detail handler).
		return true, re.JSON(http.StatusServiceUnavailable, map[string]string{
			"detail": "catalog unavailable (PostgreSQL unreachable); retry shortly",
		})
	}
	if !found {
		return true, re.JSON(http.StatusNotFound, map[string]string{
			"detail": "not hosted; resolve metadata via GET /api/papers/lookup?ids=" + scheme + ":" + id,
		})
	}
	return true, paperDetailHandler(re, canonicalReadCatalog{catalog}, paperID, requestedArxivID, ingester, converter, corpus)
}

// paperAssetTarget is the canonical serving identity a qa_ paper_id
// resolves to for the asset endpoints. Exactly one of Arxiv* / DOI is
// set; NotFound marks an unknown surrogate id.
type paperAssetTarget struct {
	// ArxivBare is the paper's bare (unversioned) arXiv id.
	ArxivBare string
	// ArxivVersioned is the bare id pinned to the highest arXiv asset
	// version the catalog holds; empty when no asset carries a version
	// (the caller then falls back to the arxiv.org latest-version
	// scrape).
	ArxivVersioned string
	// DOI is set for papers with no arXiv identity: they must be
	// served through the DOI handlers.
	DOI string
	// SourcesOnly originals are read by immutable source_id, not a fabricated
	// DOI/arXiv namespace or a mutable legacy asset key.
	SourcesOnly bool
	// NotFound is true when the qa_ id matches no papers row.
	NotFound bool
}

// resolvePaperAssetTarget maps a qa_ paper_id onto the identity its GET
// asset handlers serve. DOI-canonical is honored downstream, not here:
// an arXiv-identity paper flows back into the dispatcher's shape-(b)
// reverse lookup, which redirects to the DOI twin when a published
// asset exists. Papers whose only identity is a DOI dispatch to the DOI
// handlers directly.
func resolvePaperAssetTarget(ctx context.Context, catalog paperCatalog, paperID string) (paperAssetTarget, error) {
	detail, found, err := (canonicalReadCatalog{catalog}).GetWithAssets(ctx, paperID)
	if err != nil {
		return paperAssetTarget{}, err
	}
	if !found {
		return paperAssetTarget{NotFound: true}, nil
	}
	p := detail.Paper
	best := 0
	for _, a := range detail.Assets {
		if a.Source == "arxiv" && a.ArxivVersion > best {
			best = a.ArxivVersion
		}
	}
	switch {
	case p.ArxivID != "":
		t := paperAssetTarget{ArxivBare: p.ArxivID}
		if best > 0 {
			t.ArxivVersioned = fmt.Sprintf("%sv%d", p.ArxivID, best)
		}
		return t, nil
	case p.DOI != "":
		return paperAssetTarget{DOI: registry.NormalizeDOI(p.DOI)}, nil
	case strings.HasPrefix(p.PaperRef, "eprint:") || strings.HasPrefix(p.PaperRef, "source_url:"):
		return paperAssetTarget{SourcesOnly: true}, nil
	}
	// papers rows carry at least one external id by schema; reaching
	// here means a merged/tombstoned edge — treat as unknown rather
	// than guessing a namespace.
	return paperAssetTarget{NotFound: true}, nil
}

// doiLocalCatalog is the registry slice the DOI-input fast path needs:
// the paperCatalog seam plus the two DOI probes. *registry.Store
// satisfies it implicitly; tests fake it with maps (same pattern as
// paperCatalog).
type doiLocalCatalog interface {
	paperCatalog
	LookupDOI(ctx context.Context, doi string) (string, bool, error)
	HasPublishedAsset(ctx context.Context, doi string) (bool, error)
}

// doiServeOutcome is what decideLocalDOIServing wants the dispatcher to do.
type doiServeOutcome int

const (
	// doiServeDefer: no local answer — fall through to the OpenAlex DOI
	// resolution (its ErrDOINotFound branch re-probes the catalog).
	doiServeDefer doiServeOutcome = iota
	// doiServeDOI: the DOI namespace can serve bytes — dispatch to the
	// DOI handlers (DOI-canonical).
	doiServeDOI
	// doiServeArxiv: a papers row exists but the DOI namespace holds no
	// bytes — serve the paper's arXiv identity instead.
	doiServeArxiv
)

// decideLocalDOIServing resolves the DOI-canonical fast path for a DOI
// input using ONLY local state (registry + object store). The guard it
// applies is the mirror of the arXiv-input shape: a DOI attached purely
// by metadata backfill (the common case for arXiv-sourced papers) has no
// published asset and no DOI-keyed objects, so serving it through the
// DOI pipeline would dead-end with ErrNoDOISource even though the same
// paper's arXiv asset holds the markdown. Registry query errors surface
// as err (the dispatcher 503s — treating them as a miss would serve a
// stale 404 while local DOI bytes are in fact present).
func decideLocalDOIServing(ctx context.Context, catalog doiLocalCatalog, store objstore.Store, doi string) (doiServeOutcome, string, error) {
	_, hit, err := catalog.LookupDOI(ctx, doi)
	if err != nil || !hit {
		return doiServeDefer, "", err
	}
	servable, err := doiNamespaceServable(ctx, catalog, store, doi)
	if err != nil {
		return doiServeDefer, "", err
	}
	if servable {
		return doiServeDOI, "", nil
	}
	if twin, ok, err := doiArxivTwinFromCatalog(ctx, catalog, doi); err != nil {
		return doiServeDefer, "", err
	} else if ok {
		return doiServeArxiv, twin, nil
	}
	return doiServeDefer, "", nil
}

// doiNamespaceServable reports whether the DOI namespace can actually
// serve bytes: a published-source asset in the registry (what the
// arXiv-input redirect checks) or a markdown/pdf object under the DOI
// key layout (contributed bytes that may predate a registry sync).
func doiNamespaceServable(ctx context.Context, catalog doiLocalCatalog, store objstore.Store, doi string) (bool, error) {
	if hasPub, err := catalog.HasPublishedAsset(ctx, doi); err == nil && hasPub {
		return true, nil
	}
	if store == nil {
		return false, nil
	}
	ctx, cancel := objstore.ReadContext(ctx)
	defer cancel()
	for _, kind := range []string{"markdown", "pdf"} {
		key := paperassets.DOIAssetKey(kind, doi)
		if key == "" {
			continue
		}
		if _, exists, err := store.Stat(ctx, key); err != nil {
			return false, errors.Join(objstore.ErrUnavailable, err)
		} else if exists {
			return true, nil
		}
	}
	return false, nil
}

// doiArxivTwinFromCatalog returns the arXiv identity of the paper a DOI
// belongs to — versioned when an ingested arXiv asset carries a version,
// bare otherwise. ok=false when the DOI matches no paper or the paper
// has no arXiv identity (a true DOI-only paper). Lookup failures must not
// become a miss: the caller cannot safely choose a different namespace
// when it could not read the registered identity.
func doiArxivTwinFromCatalog(ctx context.Context, catalog doiLocalCatalog, doi string) (string, bool, error) {
	paperID, found, err := catalog.GetPaperIDByIdentity(ctx, "doi", doi)
	if err != nil || !found {
		return "", false, err
	}
	target, err := resolvePaperAssetTarget(ctx, catalog, paperID)
	if err != nil || target.NotFound {
		return "", false, err
	}
	if target.ArxivVersioned != "" {
		return target.ArxivVersioned, true, nil
	}
	// Resolving a DOI-only paper succeeds, but it is NOT an arXiv twin.
	// Returning ("", true) here sends every asset action to an arXiv
	// handler with an empty id, including markdown/status and images/zip.
	return target.ArxivBare, target.ArxivBare != "", nil
}

// splitMineruClaimRelease parses MinerU lease release paths and returns
// arxiv_id, claim_id, ok.
func splitMineruClaimRelease(raw string) (arxivID, claimID string, ok bool) {
	return splitMineruLeaseRelease(raw, actionMineruClaim, actionMineruLease)
}

// splitMineruLeaseRelease parses "<arxiv_id>/<action>/<claim_id>" for the
// supplied action names.
func splitMineruLeaseRelease(raw string, actions ...string) (arxivID, claimID string, ok bool) {
	raw = strings.Trim(raw, "/")
	parts := strings.Split(raw, "/")
	if len(parts) < 3 {
		return "", "", false
	}
	action := parts[len(parts)-2]
	matched := false
	for _, allowed := range actions {
		if action == allowed {
			matched = true
			break
		}
	}
	if !matched {
		return "", "", false
	}
	claimID = parts[len(parts)-1]
	arxivID = strings.Join(parts[:len(parts)-2], "/")
	return arxivID, claimID, true
}

// doiPrefixRE recognizes the IANA DOI prefix shape `10.<registrant>/`
// at the head of a string. The registrant is 4-9 digits per current
// IANA assignments; we don't enforce a max length on the suffix
// because DOIs in the wild are arbitrary (the openalex resolver
// applies its own 256-char cap during normalization).
var doiPrefixRE = regexp.MustCompile(`^10\.\d{4,9}/`)

// isDOICandidate reports whether s looks like a DOI worth handing off
// to the OpenAlex resolver. We use a permissive prefix check here so
// the resolver itself gets to decide what's truly valid (with its
// stricter normalizeDOI rules: max length, no control chars, etc.).
func isDOICandidate(s string) bool {
	return doiPrefixRE.MatchString(s)
}

// parseForceArxivQuery returns true when the request carries
// `?force_arxiv=1` (or `=true`). This is the per-request opt-out from
// the DOI-canonical default: with it set, the GET dispatcher serves
// the arxiv twin even when a local DOI contribution exists; without it
// (the default) DOI bytes win.
//
// Accepted truthy values: "1", "true" (case-insensitive). Anything
// else (including absent) is false — we explicitly do NOT treat
// `force_arxiv=0` as "force off DOI", since the absence of the
// parameter already means that.
func parseForceArxivQuery(re *core.RequestEvent) bool {
	v := strings.ToLower(strings.TrimSpace(re.Request.URL.Query().Get("force_arxiv")))
	return v == "1" || v == "true"
}

// applyDOICanonicalHeaders stamps the response with X-QAtlas-* headers
// describing the DOI-canonical redirect, so a client that hit the
// arxiv URL or a not-yet-normalized DOI URL learns which DOI it
// actually got served. Always sets X-QAtlas-Resolved-Id (the DOI) and
// X-QAtlas-Canonical-DOI (the same, in case clients filter on a
// DOI-specific header).
//
// arxivTwin is non-empty only for shape (b) (caller passed an arxiv
// id and we redirected to its DOI twin); when set, an extra
// X-QAtlas-Defaults-Applied entry calls out the redirect and points
// at the `?force_arxiv=1` opt-out.
//
// Safe to call before WriteHeader; the underlying DOI handlers stamp
// X-QAtlas-DOI later but don't touch X-QAtlas-Resolved-Id.
func applyDOICanonicalHeaders(re *core.RequestEvent, requestedID, doi, arxivTwin string) {
	h := re.Response.Header()
	if requestedID != "" {
		h.Set("X-QAtlas-Requested-Id", requestedID)
	}
	h.Set("X-QAtlas-Resolved-Id", doi)
	h.Set("X-QAtlas-Canonical-DOI", doi)
	if arxivTwin != "" && requestedID != doi {
		// Shape (b): arxiv → DOI redirect. Be explicit so a client
		// parsing the header can detect the redirect cleanly.
		h.Set("X-QAtlas-Defaults-Applied",
			"served_as_doi_canonical (arxiv "+arxivTwin+
				" -> DOI "+doi+"; pass ?force_arxiv=1 to opt out)")
	}
}

// dispatchGETDOIHandlers fans out to the DOI-specific GET handlers
// based on the action + statusKind the path-parsing layer produced.
// Centralised so both shape (a) and shape (b) of the canonical-DOI
// redirect go through the same handler-selection logic.
//
// catalog feeds the registry-backed handlers (figures index, single-image
// download), which resolve the DOI onto the paper's default asset.
//
// rawPath is the original "{id}/{action}" path component, used solely
// for the 404 fallback message when an unknown action sneaks through
// (shouldn't happen in practice but the parser leaves it observable).
//
// oaPdfURL is the OpenAlex open-access PDF URL for the DOI when the
// dispatcher resolved one (published-only OA work with no arxiv twin);
// "" for local-contribution dispatch. The markdown handler uses it to
// kick off a fetch + convert LRO on cache miss.
func dispatchGETDOIHandlers(
	re *core.RequestEvent,
	cfg *config.Config,
	store objstore.Store,
	catalog paperCatalog,
	converter *mineru.Converter,
	doi, action, statusKind, rawPath, oaPdfURL string,
) error {
	switch {
	case statusKind == "markdown":
		return markdownStatusByDOIHandler(re, store, converter, doi)
	case statusKind == "pdf":
		return pdfStatusByDOIHandler(re, store, doi)
	case action == "markdown":
		return getMarkdownByDOIHandler(re, cfg, store, converter, doi, oaPdfURL)
	case action == "pdf":
		return getPDFByDOIHandler(re, cfg, store, converter, doi)
	case action == "images/zip":
		return imagesZipByDOIHandler(re, store, doi)
	case action == "figures":
		return paperFiguresHandler(re, canonicalReadCatalog{catalog}, store, doi)
	case isImagesMemberAction(action):
		return paperImageGetHandler(re, canonicalReadCatalog{catalog}, store, doi, strings.TrimPrefix(action, "images/"))
	case action == "status":
		return re.JSON(http.StatusOK, map[string]any{
			"status": "available",
			"doi":    doi,
		})
	}
	return re.JSON(http.StatusNotFound, map[string]string{
		"detail": fmt.Sprintf("no GET handler for /api/papers/%s", rawPath),
	})
}

// actionLabel renders the path-tail piece of /api/papers/<id>/<...>
// for messages that suggest a retry without force_arxiv. Mirrors the
// dispatcher's statusKind/action split so the hint URL is accurate.
// The empty-action default is "markdown" — PDF delivery is disabled
// (plan §B), so we never hint at the 410 /pdf endpoint.
func actionLabel(action, statusKind string) string {
	if statusKind != "" {
		return statusKind + "/status"
	}
	if action == "" {
		return "markdown"
	}
	return action
}

// normalizeIDForDispatch strips a DOI URL prefix (https://doi.org/,
// doi:, etc.) from s so the DOI-vs-arxiv dispatch below picks up
// pasted full links. Crucially, it only normalizes when s looks
// DOI-shaped (has a URL prefix OR already matches doiPrefixRE) —
// arxiv ids are case-sensitive and NormalizeDOI lower-cases, so
// passing an arxiv id through NormalizeDOI would corrupt it. Non-DOI
// input is returned unchanged.
//
// The DOI URL prefix set is sourced from paperassets.DOIURLPrefixes
// (the single source of truth — see paperassets/doi.go). Don't inline
// a copy here.
func normalizeIDForDispatch(s string) string {
	if s == "" {
		return s
	}
	// Quick check: if s already matches the bare DOI prefix shape,
	// normalize (it's idempotent — no prefix to strip, but ensures
	// lower-casing and trimming).
	if doiPrefixRE.MatchString(s) {
		return paperassets.NormalizeDOI(s)
	}
	// Check for a DOI URL prefix (https://doi.org/, doi:, etc.) —
	// if found, normalize to extract the bare DOI.
	lower := strings.ToLower(s)
	for _, p := range paperassets.DOIURLPrefixes {
		if strings.HasPrefix(lower, p) {
			return paperassets.NormalizeDOI(s)
		}
	}
	return s
}

// resolveDOIToCanonical wraps Resolver.ResolveDOI with the additional
// safety: when no resolver is configured at all (cfg/main.go didn't
// build one), treat that as not-configured rather than panic.
func resolveDOIToCanonical(ctx context.Context, resolver *openalex.Resolver, doi string) (openalex.Resolution, error) {
	if resolver == nil {
		return openalex.Resolution{}, openalex.ErrNotConfigured
	}
	return resolver.ResolveDOI(ctx, doi)
}

// doiErrorResponse maps an openalex resolver error onto an HTTP
// response with the standard error-body shape used by the other
// handlers.
func doiErrorResponse(re *core.RequestEvent, doi string, err error) error {
	switch {
	case errors.Is(err, openalex.ErrNotConfigured):
		return re.JSON(http.StatusServiceUnavailable, map[string]any{
			"detail": "DOI resolution unavailable: QATLAS_OPENALEX_MAILTO is not configured on the server",
			"doi":    doi,
		})
	case errors.Is(err, openalex.ErrInvalidDOI):
		return re.JSON(http.StatusBadRequest, map[string]any{
			"detail": "invalid DOI: " + err.Error(),
			"doi":    doi,
		})
	case errors.Is(err, openalex.ErrDOINotFound):
		return re.JSON(http.StatusNotFound, map[string]any{
			"detail": "DOI not found in OpenAlex, or the resolved work has no fetchable full text (no arxiv twin, no OA PDF); contribute the PDF via POST /api/papers/{doi}/upload-pdf",
			"doi":    doi,
		})
	case errors.Is(err, openalex.ErrUpstream):
		return re.JSON(http.StatusBadGateway, map[string]any{
			"detail": "OpenAlex upstream error: " + err.Error(),
			"doi":    doi,
		})
	default:
		return re.JSON(http.StatusInternalServerError, map[string]any{
			"detail": "DOI resolution failed: " + err.Error(),
			"doi":    doi,
		})
	}
}

// resolveBareToVersioned takes the bare canonical arxiv id returned
// by the OpenAlex resolver and produces an id with an explicit
// version suffix. If the resolver returned an already-versioned id
// (it shouldn't, but defensive), it's returned as-is. Calls
// arxivFetcher.ResolveLatestVersion when a version probe is needed.
func resolveBareToVersioned(ctx context.Context, fetcher *arxiv.Fetcher, canonical string) (string, error) {
	parsed, perr := paperassets.Parse(canonical)
	if perr != nil {
		return "", fmt.Errorf("parse canonical %q: %w", canonical, perr)
	}
	if parsed.Version != "" {
		return canonical, nil
	}
	if fetcher == nil {
		return "", fmt.Errorf("arxiv fetcher not configured; cannot resolve latest version for %q", canonical)
	}
	versioned, err := fetcher.ResolveLatestVersion(ctx, parsed)
	if err != nil {
		return "", err
	}
	return versioned.Canonical, nil
}

// doiVersionErrorResponse maps a "DOI resolved but vN lookup failed"
// error onto an HTTP response. Keeps it visually distinct from
// doiErrorResponse so the caller can tell whether the failure was at
// OpenAlex (DOI → canonical) or arxiv.org (canonical → vN).
func doiVersionErrorResponse(re *core.RequestEvent, doi, canonical string, err error) error {
	switch {
	case errors.Is(err, arxiv.ErrNotFound):
		return re.JSON(http.StatusNotFound, map[string]any{
			"detail":    "DOI resolved to arxiv id " + canonical + " but arxiv abs page returned 404 (paper retracted or never indexed)",
			"doi":       doi,
			"canonical": canonical,
		})
	case errors.Is(err, arxiv.ErrRateLimited):
		return re.JSON(http.StatusServiceUnavailable, map[string]any{
			"detail":    "arxiv version-resolution rate-limited; retry shortly",
			"doi":       doi,
			"canonical": canonical,
		})
	case errors.Is(err, arxiv.ErrUpstream):
		return re.JSON(http.StatusBadGateway, map[string]any{
			"detail":    "arxiv version-resolution upstream error: " + err.Error(),
			"doi":       doi,
			"canonical": canonical,
		})
	default:
		return re.JSON(http.StatusInternalServerError, map[string]any{
			"detail":    "resolve latest version for " + canonical + " failed: " + err.Error(),
			"doi":       doi,
			"canonical": canonical,
		})
	}
}

// ---------------------------------------------------------------------------
// stats
// ---------------------------------------------------------------------------

// paperStatsHandler answers GET /api/papers/stats — exposing the
// registry aggregate counters by lifecycle status so the SPA can show
// paper-collection tiles on the home page.
//
// When the registry is unreachable (PostgreSQL down, or QATLAS_POSTGRES_DSN unset in
// local dev) we degrade to {available:false} rather than 500 — the
// frontend simply hides the tiles.
func paperStatsHandler(re *core.RequestEvent, catalog *registry.Store, showCoverage bool) error {
	ctx := re.Request.Context()
	stats, err := catalog.QueryStats(ctx)
	if err != nil {
		if !errors.Is(err, registry.ErrCatalogUnavailable) {
			slog.Warn("papers: QueryStats failed for /api/papers/stats", "error", err)
		}
		return re.JSON(http.StatusOK, map[string]any{"available": false})
	}
	body := map[string]any{
		"available":          true,
		"total":              stats.Total,
		"pending":            stats.Pending,
		"ready":              stats.Ready,
		"failed":             stats.Failed,
		"converted_markdown": stats.ConvertedMarkdown,
	}
	if showCoverage {
		body["coverage"] = map[string]int{
			"active_papers":       stats.ActivePapers,
			"registered_pdf":      stats.RegisteredPDF,
			"registered_markdown": stats.RegisteredMD,
			"needs_mineru":        stats.NeedsMineru,
		}
	}
	return re.JSON(http.StatusOK, body)
}

// ---------------------------------------------------------------------------
// needs-mineru
// ---------------------------------------------------------------------------

// needsMineruHandler answers GET /api/papers/needs-mineru.
//
// The registry query already filters out assets with an active lease,
// so the response is the list of papers with a PDF, no markdown, and no
// live lease — ready to be claimed and converted. When the registry is
// unreachable we return an empty list with available:false rather than 500.
func needsMineruHandler(re *core.RequestEvent, catalog *registry.Store) error {
	limit, _ := strconv.Atoi(re.Request.URL.Query().Get("limit"))
	if limit < 1 {
		limit = 10
	} else if limit > 100 {
		limit = 100
	}
	ctx := re.Request.Context()
	rows, err := catalog.NeedsMineru(ctx, limit)
	if err != nil {
		if errors.Is(err, registry.ErrCatalogUnavailable) {
			return re.JSON(http.StatusOK, map[string]any{
				"papers": []any{}, "returned": 0, "available": false,
			})
		}
		return re.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
	}
	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		pdfKey := r.PDFPath
		if pdfKey != "" {
			pdfKey = "pdf/" + pdfKey
		}
		out = append(out, map[string]any{
			"paper_id":         r.PaperID,
			"arxiv_id":         r.ArxivID,
			"key":              r.ArxivID,
			"pdf_path":         pdfKey,
			"claimed":          false,
			"claim_expires_at": nil,
			"claim_requester":  nil,
		})
	}
	return re.JSON(http.StatusOK, map[string]any{
		"papers":    out,
		"returned":  len(out),
		"available": true,
	})
}

// ---------------------------------------------------------------------------
// MinerU claim handlers
// ---------------------------------------------------------------------------

// mineruClaimHandler answers POST /api/papers/{arxiv_id}/mineru-claim
// and POST /api/v1/papers/{arxiv_id}/mineru-lease.
//
// The lease lets a contributor reserve a paper for MinerU conversion
// without other contributors stepping on the same work. The response
// is a Claim record carrying:
//
//   - pdf_url: a short-lived public URL the contributor's MinerU job
//     pulls the PDF bytes from. **Preferred: RustFS presigned GET URL**
//     (24h TTL, served via the edge's QATLAS_S3_PUBLIC_ENDPOINT) — this
//     is the canonical bytes our catalog references, with the sha256
//     match guaranteed. **Fallback: arxiv.org versioned URL** when the
//     object store can't presign (LocalStore dev backend, S3 transient
//     error). The arxiv fallback only works for new-style IDs and for
//     old-style IDs we still have the subject prefix for — pre-2007
//     papers stored as bare IDs (catalog ingest dropped the prefix)
//     fall through entirely if presign is unavailable; that's
//     acceptable because production always has S3 backend.
//   - pdf_sha256: the sha256 of the PDF currently stored in the
//     catalog's RustFS, read from the object's user metadata. The
//     contributor SHOULD verify the bytes they fetched match this hash
//     before running MinerU; on upload-mineru the server re-checks
//     this hash and refuses 400 on mismatch. May be empty for legacy
//     objects (uploaded before sidecar metadata persistence) — in that
//     case verification is skipped and the contributor's bytes are
//     trusted as a backfill.
//
// The lease itself is granted atomically by the catalog (single
// PostgreSQL row lock/update that only matches when the paper has a PDF,
// lacks markdown, and has no live claim).
func mineruClaimHandler(re *core.RequestEvent, cfg *config.Config, store objstore.Store, catalog *registry.Store, arxivID string, ttl int) error {
	ctx := re.Request.Context()
	canonical, ok := paperassets.ValidateUploadID(arxivID)
	if !ok {
		return re.JSON(http.StatusBadRequest, map[string]string{
			"detail": fmt.Sprintf("invalid arxiv_id for claim: %q (version suffix vN required)", arxivID),
		})
	}

	requester := ""
	if cfg.UserHeader != "" {
		requester = re.Request.Header.Get(cfg.UserHeader)
	}

	// External arXiv links do not redistribute server bytes. When the master
	// switch is enabled, use an authenticated exact-source locator instead of
	// issuing a bucket presign that would bypass future access revocation.
	pdfURL := arxivVersionedURL(canonical)
	pdfSha256, sourceID := "", ""
	if contentAccessEnabled(cfg) {
		rp, src, accessErr := sourceForAccess(ctx, store, catalog, canonical, "", "")
		if accessErr != nil {
			return contentAccessErrorResponse(re, accessErr)
		}
		pdfURL = "/api/papers/" + rp.canonical + "/pdf?source_id=" + src.SourceID
		pdfSha256, sourceID = src.Sha256, src.SourceID
	}

	// Routes address papers by arXiv id; the registry leases by surrogate
	// paper_id, so resolve through the arXiv identity key first.
	paperID, found, err := catalog.LookupByIdentity(ctx, registry.ArxivKey(registry.NormalizeArxivID(canonical)))
	if err != nil {
		return re.JSON(http.StatusServiceUnavailable, map[string]string{
			"detail": "catalog unavailable (PostgreSQL unreachable); retry shortly",
		})
	}
	if !found {
		return re.JSON(http.StatusNotFound, map[string]string{
			"detail": fmt.Sprintf("%s cannot be leased: no PDF in catalog, or markdown already exists. Upload the PDF first via /api/papers/{arxiv_id}/upload-pdf", canonical),
		})
	}

	grant, err := catalog.Lease(ctx, paperID, requester, ttl)
	if err != nil {
		switch {
		case errors.Is(err, registry.ErrCatalogUnavailable):
			return re.JSON(http.StatusServiceUnavailable, map[string]string{
				"detail": "catalog unavailable (PostgreSQL unreachable); retry shortly",
			})
		case errors.Is(err, registry.ErrNotLeasable):
			return re.JSON(http.StatusNotFound, map[string]string{
				"detail": fmt.Sprintf("%s cannot be leased: no PDF in catalog, or markdown already exists. Upload the PDF first via /api/papers/{arxiv_id}/upload-pdf", canonical),
			})
		}
		var dupErr *registry.ErrAlreadyLeased
		if errors.As(err, &dupErr) {
			return re.JSON(http.StatusConflict, map[string]any{
				"detail": map[string]any{
					"message":          fmt.Sprintf("%s is already leased", canonical),
					"lease_id":         dupErr.Existing.LeaseID,
					"lease_expires_at": dupErr.Existing.ExpiresAt.UTC().Format(time.RFC3339),
					"lease_requester":  dupErr.Existing.Holder,
				},
			})
		}
		return re.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
	}
	if pdfSha256 == "" {
		pdfSha256 = grant.PDFSha256
	}

	slog.Info("mineru lease granted",
		"arxiv_id", canonical,
		"paper_id", grant.PaperID,
		"requester", requester,
		"lease_id", grant.LeaseID,
		"ttl_seconds", grant.TTLSeconds,
		"pdf_sha256_known", pdfSha256 != "",
	)
	resp := map[string]any{
		"lease_id":    grant.LeaseID,
		"paper_id":    grant.PaperID,
		"arxiv_id":    canonical,
		"key":         paperassets.StorageKey(canonical),
		"created_at":  grant.CreatedAt.UTC().Format(time.RFC3339),
		"expires_at":  grant.ExpiresAt.UTC().Format(time.RFC3339),
		"ttl_seconds": grant.TTLSeconds,
	}
	if requester != "" {
		resp["requester"] = requester
	}
	if pdfURL != "" {
		resp["pdf_url"] = pdfURL
	}
	if pdfSha256 != "" {
		resp["pdf_sha256"] = pdfSha256
	}
	if sourceID != "" {
		resp["source_id"] = sourceID
		resp["pdf_requires_auth"] = true
	}
	return re.JSON(http.StatusCreated, resp)
}

// claimPDFTTL is how long the PDF presigned URL stays valid. 24h gives
// MinerU plenty of headroom (typical batch takes minutes to a few hours
// even under load) without making the URL useful as a generic
// distribution channel — by the time anyone could leak and weaponise
// it, it's already expired.
const claimPDFTTL = 24 * time.Hour

// claimPDFURL returns the URL the contributor's MinerU job will fetch
// the PDF from. Preferred: short-lived RustFS presigned GET pointing at
// our canonical bytes. Fallback: arxiv.org versioned URL — only useful
// for IDs that arxiv itself can resolve (new-style + old-style with
// subject prefix; bare old-style "9508027v3" would 404 on arxiv).
//
// LocalStore (dev backend) reports PresignGet supported=false and we
// fall through to arxiv; tests with httptest are fine because they
// stub the MinerU side, not the URL fetch itself.
func claimPDFURL(ctx context.Context, store objstore.Store, canonical string) string {
	// LocateAsset probes the post-A1 layout first and falls back to
	// the legacy bare-stem layout for old-style canonical ids — that's
	// the same dual-read pattern used by markdown serve and converter
	// startup. The candidate-stem resolver (ResolveAssetsViaStore) is
	// kept as a last-resort fallback for non-canonical key shapes that
	// pre-date even the bare-stem layout (e.g. early SafeKey'd dev
	// stores); production has never written those, but the resolver
	// stays free since it only fires when both modern layouts miss.
	pdfKey, _, exists, err := paperassets.LocateAssetByID(ctx, store, "pdf", canonical)
	if err == nil && !exists {
		if resolved := paperassets.ResolveAssetsViaStore(ctx, store, canonical); resolved.PDFPath != "" {
			pdfKey = resolved.PDFPath
		}
	}
	if url, ok, err := store.PresignGet(ctx, pdfKey, claimPDFTTL); err == nil && ok && url != "" {
		return url
	}
	return arxivVersionedURL(canonical)
}

// lookupStoredPDFSha256 returns the sha256 (lowercase hex) of the
// currently-stored PDF for canonical, read from object user metadata.
// Returns "" when the object has no sha256 metadata (legacy upload,
// LocalStore without sidecar, or backend that doesn't surface
// metadata) — callers MUST treat empty as "verification unavailable"
// rather than "verification failed".
func lookupStoredPDFSha256(ctx context.Context, store objstore.Store, canonical string) string {
	pdfKey, info, exists, err := paperassets.LocateAssetByID(ctx, store, "pdf", canonical)
	if err != nil || !exists {
		// Try the candidate-stem resolver as last-resort fallback for
		// non-canonical key shapes that pre-date both modern layouts.
		if resolved := paperassets.ResolveAssetsViaStore(ctx, store, canonical); resolved.PDFPath != "" {
			if alt, ok, err := store.Stat(ctx, resolved.PDFPath); err == nil && ok {
				info = alt
			}
		}
	}
	_ = pdfKey // only consumed indirectly via info
	if info.Metadata == nil {
		return ""
	}
	return strings.ToLower(info.Metadata["sha256"])
}

func mineruClaimReleaseHandler(re *core.RequestEvent, catalog *registry.Store, arxivID, claimID string) error {
	canonical, ok := paperassets.ValidateUploadID(arxivID)
	if !ok {
		return re.JSON(http.StatusBadRequest, map[string]string{
			"detail": fmt.Sprintf("invalid arxiv_id for claim release: %q", arxivID),
		})
	}
	ctx := re.Request.Context()
	paperID, found, err := catalog.LookupByIdentity(ctx, registry.ArxivKey(registry.NormalizeArxivID(canonical)))
	if err != nil {
		return re.JSON(http.StatusServiceUnavailable, map[string]string{
			"detail": "catalog unavailable (PostgreSQL unreachable); retry shortly",
		})
	}
	if !found {
		// Unknown paper — nothing holds a lease for it; idempotent 204.
		re.Response.WriteHeader(http.StatusNoContent)
		return nil
	}
	err = catalog.ReleaseLease(ctx, paperID, claimID)
	if err != nil {
		if errors.Is(err, registry.ErrIDMismatch) {
			return re.JSON(http.StatusConflict, map[string]string{
				"detail": "lease_id does not match the active lease",
			})
		}
		if errors.Is(err, registry.ErrCatalogUnavailable) {
			return re.JSON(http.StatusServiceUnavailable, map[string]string{
				"detail": "catalog unavailable (PostgreSQL unreachable); retry shortly",
			})
		}
		return re.JSON(http.StatusInternalServerError, map[string]string{"detail": err.Error()})
	}
	re.Response.WriteHeader(http.StatusNoContent)
	return nil
}

// ---------------------------------------------------------------------------
// Upload handlers
// ---------------------------------------------------------------------------

func uploadPDFHandler(re *core.RequestEvent, cfg *config.Config, store objstore.Store, catalog *registry.Store, arxivID string) error {
	return uploadFrozenPDF(re, cfg, store, catalog, nil, arxivID, false)
}

func uploadMinerUHandler(re *core.RequestEvent, cfg *config.Config, store objstore.Store, catalog *registry.Store, arxivID string) error {
	return uploadFrozenMinerU(re, cfg, store, catalog, arxivID, false)
}

// ---------------------------------------------------------------------------
// Helpers
// ---------------------------------------------------------------------------

// uploadError is the typed error from the upload helpers — carries the
// HTTP status code so the route handler can faithfully surface it.
type uploadError struct {
	Status int
	Detail string
}

func (e *uploadError) Error() string { return e.Detail }

// uploadOutcome captures what happened to a single store key after the
// upload-one helper ran. The handler uses kind to map onto HTTP status
// (written / unchanged → 200/201; conflict → 409); existingSha and the
// response builder use it to populate the JSON body.
type uploadOutcome struct {
	kind        outcomeKind
	existingSha string
}

// existingShaJSON returns the existing-object sha256 in a form suitable
// for a JSON response: a hex string when known, nil ("null" on the wire)
// when the existing object had no sha256 metadata.
func (o uploadOutcome) existingShaJSON() any {
	if o.existingSha == "" {
		return nil
	}
	return o.existingSha
}

type outcomeKind int

const (
	outcomeWritten   outcomeKind = iota // object freshly stored (or replaced via overwrite)
	outcomeUnchanged                    // existing object has the same sha256 — zero writes
	outcomeConflict                     // existing differs and overwrite was not requested
)

// uploadOne is the conditional-write driver shared by uploadPDFHandler
// and uploadMinerUHandler. It encodes the new race-safe contract:
//
//   - Without overwrite:
//     1. Try `Put + If-None-Match: "*"`. On success, return Written.
//     2. On 412 PreconditionFailed: Stat the existing object, compare
//     sha256 metadata. Match → Unchanged (idempotent re-upload).
//     Mismatch (or missing) → Conflict.
//     3. On the rare "412 then key disappears" race, retry the
//     create-only Put once; if even that 412s, return Conflict.
//
//   - With overwrite:
//     1. Stat first. If sha256 matches, return Unchanged (zero writes —
//     same content-aware idempotency the old code had, preserved).
//     2. Otherwise, unconditional Put. We deliberately do NOT use
//     If-Match here: paper assets are mostly single-writer per
//     arxiv_id, and the CAS-retry-loop adds complexity without much
//     benefit when the operator already opted in to "replace". The
//     S3 backend's bucket versioning preserves the prior version so
//     the loser of a true concurrent overwrite stays recoverable.
//
//   - LocalStore fallback: LocalStore implements If-None-Match="*" via
//     atomic os.Link (so create-only really is race-safe even on local
//     dev). If a future backend returns ErrPreconditionUnsupported we
//     fall through to the Stat+classify path — same correctness story
//     as the old non-conditional code on that backend.
//
// body is a stagedBody (in-memory for small uploads, tmp-file for
// large ones — see stagedupload.go). uploadOne opens it up to twice:
// once for the initial Put, once on the rare retry path. body itself
// is owned by the caller (handler defers Close); uploadOne does not
// close it.
//
// label is the human-readable kind ("PDF" / "metadata" / "markdown")
// embedded in the wrapped error message for ops triage.
func uploadOne(
	ctx context.Context,
	store objstore.Store,
	key string,
	body stagedBody,
	contentType string,
	overwrite bool,
	label string,
) (uploadOutcome, error) {
	sha := body.Sha256()
	size := body.Size()
	metadata := map[string]string{"sha256": sha}

	// putOnce opens the staged body once, fires a single conditional
	// Put, and ensures the reader is closed. Each retry of uploadOne
	// calls putOnce fresh so multiple Open() calls don't share an fd.
	putOnce := func(opts objstore.PutOptions) error {
		r, err := body.Open()
		if err != nil {
			return fmt.Errorf("open staged body: %w", err)
		}
		defer r.Close()
		_, err = store.PutWithOptions(ctx, key, r, size, opts)
		return err
	}

	if !overwrite {
		err := putOnce(objstore.PutOptions{
			ContentType: contentType,
			Metadata:    metadata,
			IfNoneMatch: "*",
		})
		if err == nil {
			return uploadOutcome{kind: outcomeWritten}, nil
		}
		if !objstore.IsPreconditionFailed(err) {
			// Anything other than 412 is a real failure (network, auth,
			// backend doesn't speak preconditions, etc.). Bubble up.
			// Both backends we support (S3/RustFS and LocalStore) DO
			// implement If-None-Match="*", so ErrPreconditionUnsupported
			// here would mean a misconfigured / new backend — louder
			// failure is better than silently degrading to the racy
			// non-conditional path.
			return uploadOutcome{}, fmt.Errorf("put %s (%s): %w", key, label, err)
		}
		// 412 → object exists; fall through to Stat+classify.
	}

	info, exists, err := store.Stat(ctx, key)
	if err != nil {
		return uploadOutcome{}, fmt.Errorf("stat %s (%s): %w", key, label, err)
	}
	existingSha := ""
	if exists && info.Metadata != nil {
		existingSha = info.Metadata["sha256"]
	}

	if exists && existingSha != "" && existingSha == sha {
		return uploadOutcome{kind: outcomeUnchanged, existingSha: existingSha}, nil
	}

	if !overwrite {
		if exists {
			return uploadOutcome{kind: outcomeConflict, existingSha: existingSha}, nil
		}
		// Object got created (we saw 412) and then deleted before our
		// Stat. Retry the create-only Put exactly once; if it 412s
		// again, give up and report Conflict. Looping further would
		// risk livelock against an aggressive concurrent writer.
		err := putOnce(objstore.PutOptions{
			ContentType: contentType,
			Metadata:    metadata,
			IfNoneMatch: "*",
		})
		if err == nil {
			return uploadOutcome{kind: outcomeWritten}, nil
		}
		if objstore.IsPreconditionFailed(err) {
			return uploadOutcome{kind: outcomeConflict}, nil
		}
		return uploadOutcome{}, fmt.Errorf("put %s (%s) after race: %w", key, label, err)
	}

	// Overwrite path: unconditional Put. Bucket versioning preserves
	// the prior version when enabled on the S3 backend.
	if err := putOnce(objstore.PutOptions{
		ContentType: contentType,
		Metadata:    metadata,
	}); err != nil {
		return uploadOutcome{}, fmt.Errorf("put %s (%s): %w", key, label, err)
	}
	return uploadOutcome{kind: outcomeWritten, existingSha: existingSha}, nil
}

// normaliseSha256Hex returns the lower-case hex digest when v looks
// like a 64-char sha256 hex string, else "". Used to scrub the
// expected_sha256 query param into a comparable form (or drop it).
func normaliseSha256Hex(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	if len(v) != 64 {
		return ""
	}
	for _, c := range v {
		if !(c >= '0' && c <= '9') && !(c >= 'a' && c <= 'f') {
			return ""
		}
	}
	return v
}

func jsonBody(re *core.RequestEvent, payload any) error {
	re.Response.Header().Set("Content-Type", "application/json")
	enc := json.NewEncoder(re.Response)
	return enc.Encode(payload)
}
