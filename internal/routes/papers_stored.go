package routes

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/config"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/objstore"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/paperassets"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/paperbundle"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/registry"
	"github.com/pocketbase/pocketbase/core"
)

type storedCatalog interface {
	contentCatalog
	PaperAbstract(context.Context, string) (string, error)
}

// GET /api/papers/stored?id=...&format=abstract|md|json is a projection
// of already stored data. It never acquires, freezes, repairs, queues, or
// reads a PDF. Availability of one member is not whole-bundle readiness.
func paperStoredHandler(re *core.RequestEvent, cfg *config.Config, store objstore.Store, catalog storedCatalog) error {
	q, err := url.ParseQuery(re.Request.URL.RawQuery)
	if err != nil {
		return badStoredSelector(re)
	}
	for k, values := range q {
		if len(values) != 1 || strings.TrimSpace(values[0]) == "" {
			return badStoredSelector(re)
		}
		switch k {
		case "id", "format", "source_id", "revision", "version":
		case "legacy", "describe":
			if values[0] != "1" {
				return badStoredSelector(re)
			}
		default:
			return badStoredSelector(re)
		}
	}
	id, kind := normalizeIDForDispatch(q.Get("id")), q.Get("format")
	if id == "" || (kind != "abstract" && kind != "md" && kind != "json") ||
		(q.Has("describe") && kind != "json") || (q.Has("legacy") && (kind != "md" || q.Has("source_id") || q.Has("revision"))) ||
		(kind == "abstract" && len(q) != 2) {
		return badStoredSelector(re)
	}
	re.Response.Header().Set("Cache-Control", "private, no-store")
	re.Response.Header().Set("X-Content-Type-Options", "nosniff")
	re.Response.Header().Set("X-QAtlas-Stored", "1")
	if kind != "abstract" && !contentAccessEnabled(cfg) {
		return re.JSON(404, map[string]string{"detail": "paper access disabled"})
	}
	// A pinned export reads and verifies both the manifest and its member.
	// Keep metadata probes short and share one budget across both objects.
	budget := objstore.ReadContext
	if kind != "abstract" && !q.Has("describe") && !q.Has("legacy") {
		budget = objstore.ContentContext
	}
	ctx, cancel := budget(re.Request.Context())
	defer cancel()
	rp, status, detail := resolveCanonicalPaper(ctx, catalog, id)
	if status != 0 {
		return blockResolveError(re, status, detail)
	}
	pid := rp.canonical
	applyResolutionHeaders(re.Response, rp.resolution)
	re.Response.Header().Set("X-QAtlas-Paper-Id", pid)
	if kind == "abstract" {
		text, err := catalog.PaperAbstract(ctx, pid)
		if err != nil {
			return re.JSON(503, map[string]string{"detail": "registry unavailable"})
		}
		if strings.TrimSpace(text) == "" {
			return storedMissing(re, pid, "abstract")
		}
		return re.JSON(200, map[string]string{"paper_id": pid, "abstract": text, "source": "registry", "scope": "work"})
	}
	if store == nil {
		return re.JSON(503, map[string]string{"detail": "object store unavailable"})
	}
	return storedDerivative(re, ctx, store, catalog, rp, q, kind, id)
}

func badStoredSelector(re *core.RequestEvent) error {
	return re.JSON(http.StatusBadRequest, map[string]string{"detail": "invalid stored content selector"})
}

func storedMissing(re *core.RequestEvent, pid, what string) error {
	return re.JSON(http.StatusNotFound, map[string]string{
		"code": "not_stored", "paper_id": pid,
		"detail": what + " not stored for this selection. No PDF acquisition or conversion was started.",
	})
}

func storedDerivative(re *core.RequestEvent, ctx context.Context, store objstore.Store, catalog contentCatalog, rp resolvedPaper, q url.Values, kind, id string) error {
	pid := rp.canonical
	missing := func(what string) error { return storedMissing(re, pid, what) }
	var err error
	version := 0
	if q.Has("version") {
		version, err = strconv.Atoi(strings.TrimPrefix(q.Get("version"), "v"))
		if err != nil || version < 1 {
			return badStoredSelector(re)
		}
	}
	if parsed, e := paperassets.Parse(id); e == nil && parsed.IsValid() && parsed.Version != "" {
		n := registry.ArxivVersionOf(parsed.Canonical)
		if n < 1 || version > 0 && n != version {
			return badStoredSelector(re)
		}
		version = n
	}
	source, revision := q.Get("source_id"), q.Get("revision")
	var b registry.ParseBundle
	var found bool
	if revision != "" {
		b, found, err = catalog.GetParseBundle(ctx, pid, revision)
		if err != nil {
			return contentBundleErrorResponse(re, err)
		}
		if !found {
			return missing("parse revision")
		}
		if b.RevisionID != revision || b.PaperID != pid {
			return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
		}
		if source != "" && b.SourceID != source {
			return re.JSON(409, map[string]string{"detail": "source/revision mismatch"})
		}
		source = b.SourceID
	}
	var src registry.PaperSource
	if source != "" {
		src, found, err = catalog.GetPaperSource(ctx, pid, source)
		if err != nil {
			return contentBundleErrorResponse(re, err)
		}
		if !found || src.SourceID != source || version > 0 && sourceOriginVersion(src.Origin) != version {
			return missing("source/version")
		}
	} else {
		d, ok, e := catalog.GetWithAssets(ctx, pid)
		if e != nil {
			return contentBundleErrorResponse(re, e)
		}
		if !ok || d == nil || d.Paper == nil || d.Paper.PaperID != pid {
			return missing("paper")
		}
		if version > 0 {
			if d.Paper.ArxivID == "" {
				return missing("arXiv version")
			}
			id = registry.NormalizeArxivID(d.Paper.ArxivID) + "v" + strconv.Itoa(version)
		}
		var asset *registry.Asset
		src, asset, found, err = selectStatusPDF(ctx, catalog, d, id)
		if err != nil {
			return contentBundleErrorResponse(re, err)
		}
		if q.Has("legacy") {
			// A legacy export is explicitly requested and never counts as a
			// complete parse. Never infer a mutable key from a request path.
			if asset == nil && found {
				asset = legacyAssetForSource(d, src)
			}
			if asset == nil || asset.MinerUMDPath == "" {
				return missing("legacy Markdown")
			}
			return storedLegacyMarkdown(re, ctx, store, *asset)
		}
		if !found {
			return missing("parsed source")
		}
	}
	if src.PaperID != pid || src.SourceID == "" {
		return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
	}
	if revision == "" {
		b, err = storedSourceBundle(ctx, catalog, src)
		if err != nil {
			return contentBundleErrorResponse(re, err)
		}
		if b.RevisionID == "" {
			return missing("published parse")
		}
	}
	return serveStoredMember(re, ctx, store, b, src, kind, q.Has("describe"))
}

// The current revision is global to the paper. For a pinned older source
// select its newest published bundle, ignoring comments-only revisions.
func storedSourceBundle(ctx context.Context, catalog contentCatalog, src registry.PaperSource) (registry.ParseBundle, error) {
	var b registry.ParseBundle
	revs, err := catalog.ListParseRevisions(ctx, src.PaperID)
	if err != nil {
		return b, err
	}
	for i := len(revs) - 1; i >= 0; i-- {
		r := revs[i]
		if r.SourceID != src.SourceID || (b.RevisionID != "" && !r.IsCurrent) {
			continue
		}
		candidate, found, err := catalog.GetParseBundle(ctx, src.PaperID, r.RevisionID)
		if err != nil {
			return b, err
		}
		if !found {
			continue
		}
		if candidate.RevisionID != r.RevisionID {
			return b, paperbundle.ErrIntegrity
		}
		b = candidate
		if r.IsCurrent {
			break
		}
	}
	return b, nil
}

func serveStoredMember(re *core.RequestEvent, ctx context.Context, store objstore.Store, b registry.ParseBundle, src registry.PaperSource, kind string, describe bool) error {
	pid := src.PaperID
	if err := checkBundlePins(b, src); err != nil {
		return contentBundleErrorResponse(re, err)
	}
	re.Response.Header().Set("X-QAtlas-Source-Id", src.SourceID)
	re.Response.Header().Set("X-QAtlas-Parse-Revision", b.RevisionID)
	if describe {
		return re.JSON(200, map[string]string{"paper_id": pid, "source_id": src.SourceID, "revision_id": b.RevisionID, "artifact_sha256": b.ArtifactSha256, "schema": b.Schema, "schema_version": b.SchemaVersion})
	}
	raw, err := contentReadVerifiedObject(ctx, store, b.ManifestKey, b.ManifestSHA256)
	if err != nil {
		return contentBundleErrorResponse(re, err)
	}
	var m paperbundle.Manifest
	if json.Unmarshal(raw, &m) != nil || paperbundle.ValidateManifest(m) != nil || m.PaperID != pid || m.SourceID != src.SourceID || m.RevisionID != b.RevisionID ||
		m.SourcePDFSHA256 != src.Sha256 || m.MiddlePath != b.MiddlePath || m.MarkdownPath != b.MarkdownPath {
		return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
	}
	middle, ok := m.Member(m.MiddlePath)
	if !ok || middle.SHA256 != b.ArtifactSha256 {
		return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
	}
	member, mime := m.MarkdownPath, "text/markdown; charset=utf-8"
	if kind == "json" {
		member, mime = m.MiddlePath, "application/json"
	}
	data, err := verifiedBundleMember(ctx, store, b, m, member)
	if err != nil {
		return contentBundleErrorResponse(re, err)
	}
	if len(data) == 0 || !utf8.Valid(data) || (kind == "json" && !json.Valid(data)) {
		return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
	}
	entry, _ := m.Member(member)
	re.Response.Header().Set("X-QAtlas-Sha256", entry.SHA256)
	return re.Blob(http.StatusOK, mime, data)
}

func legacyAssetForSource(d *registry.PaperDetail, src registry.PaperSource) *registry.Asset {
	v := sourceOriginVersion(src.Origin)
	published := strings.HasPrefix(src.Origin, "doi:") || strings.HasPrefix(src.Origin, "published")
	for i, a := range d.Assets {
		if (v > 0 && a.Source == "arxiv" && a.ArxivVersion == v) || (published && a.Source == "published") {
			return &d.Assets[i]
		}
	}
	return nil
}

func storedLegacyMarkdown(re *core.RequestEvent, ctx context.Context, store objstore.Store, a registry.Asset) error {
	name := strings.TrimPrefix(a.MinerUMDPath, "markdown/")
	if !strings.HasSuffix(name, ".md") || paperbundle.ValidateMemberPath(name) != nil || strings.TrimSuffix(name, ".md") != strings.TrimSuffix(strings.TrimPrefix(a.PDFPath, "pdf/"), ".pdf") {
		return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
	}
	r, _, err := store.Get(ctx, "markdown/"+name)
	if err != nil {
		return contentBundleErrorResponse(re, err)
	}
	defer r.Close()
	const maxLegacy = 32 << 20
	data, err := io.ReadAll(io.LimitReader(r, maxLegacy+1))
	if err != nil {
		return contentBundleErrorResponse(re, err)
	}
	if len(data) > maxLegacy || len(data) == 0 || !utf8.Valid(data) {
		return contentBundleErrorResponse(re, paperbundle.ErrIntegrity)
	}
	re.Response.Header().Set("X-QAtlas-Legacy", "unverified")
	re.Response.Header().Set("X-QAtlas-Sha256", paperbundle.SHA256(data))
	return re.Blob(200, "text/markdown; charset=utf-8", data)
}
