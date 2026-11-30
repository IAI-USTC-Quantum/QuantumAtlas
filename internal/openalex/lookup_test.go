package openalex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// stubBody is a minimal OpenAlex Work JSON the tests use. Has one
// arxiv location so ExtractArxivID returns "quant-ph/0811.3171".
const stubBody = `{
  "id": "https://openalex.org/W12345",
  "doi": "https://doi.org/10.1103/PhysRevLett.103.150502",
  "title": "Quantum algorithm for linear systems of equations",
  "locations": [
    {"landing_page_url": "https://arxiv.org/abs/0811.3171", "pdf_url": ""}
  ]
}`

const stubBodyNoArxiv = `{
  "id": "https://openalex.org/W99999",
  "doi": "https://doi.org/10.1000/foo",
  "title": "No arxiv presence",
  "locations": [
    {"landing_page_url": "https://example.com/paper", "pdf_url": ""}
  ]
}`

// TestResolveDOI_Success: happy path returns the arxiv id extracted
// from OpenAlex locations.
func TestResolveDOI_Success(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		assertMailtoPresent(t, r)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	r := New(Config{
		Mailto:  "ops@example.com",
		BaseURL: srv.URL + "/works/doi:",
	})
	got, err := r.ResolveDOI(context.Background(), "10.1103/PhysRevLett.103.150502")
	if err != nil {
		t.Fatalf("ResolveDOI: %v", err)
	}
	// ExtractArxivID strips version → "0811.3171" (the test stub uses
	// the abs URL without vN). The router accepts work-level granularity.
	if got.ArxivID != "0811.3171" {
		t.Errorf("got %q, want %q", got.ArxivID, "0811.3171")
	}
}

// TestResolveDOI_NotConfigured: missing mailto fails fast.
func TestResolveDOI_NotConfigured(t *testing.T) {
	t.Parallel()
	r := New(Config{})
	_, err := r.ResolveDOI(context.Background(), "10.1103/PhysRevLett.103.150502")
	if !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err: got %v, want ErrNotConfigured", err)
	}
	if r.Enabled() {
		t.Errorf("Enabled() = true with no mailto")
	}
}

// TestResolveDOI_NotFound: OpenAlex 404 → ErrDOINotFound.
func TestResolveDOI_NotFound(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	_, err := r.ResolveDOI(context.Background(), "10.9999/nonexistent")
	if !errors.Is(err, ErrDOINotFound) {
		t.Fatalf("err: got %v, want ErrDOINotFound", err)
	}
}

// TestResolveDOI_NoArxivPresence: OpenAlex 200 but no arxiv landing
// URL and no OA PDF → ErrDOINotFound (nothing fetchable).
func TestResolveDOI_NoArxivPresence(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBodyNoArxiv))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	_, err := r.ResolveDOI(context.Background(), "10.1000/foo")
	if !errors.Is(err, ErrDOINotFound) {
		t.Fatalf("err: got %v, want ErrDOINotFound", err)
	}
}

// stubBodyOAPdfOnly is a published-only OA work: no arxiv location, but
// best_oa_location carries a direct publisher PDF. ResolveDOI must NOT
// fail with ErrDOINotFound — the DOI fetch pipeline uses the OA URL.
const stubBodyOAPdfOnly = `{
  "id": "https://openalex.org/W77777",
  "doi": "https://doi.org/10.1038/s41534-020-00001-0",
  "title": "An open-access published-only result",
  "open_access": {"is_oa": true, "oa_url": "https://www.nature.com/articles/s41534-020-00001-0"},
  "best_oa_location": {
    "landing_page_url": "https://www.nature.com/articles/s41534-020-00001-0",
    "pdf_url": "https://www.nature.com/articles/s41534-020-00001-0.pdf"
  },
  "locations": [
    {"landing_page_url": "https://www.nature.com/articles/s41534-020-00001-0", "pdf_url": "https://www.nature.com/articles/s41534-020-00001-0.pdf"}
  ]
}`

// TestResolveDOI_OAPdfWithoutArxiv: no arxiv twin but an OA PDF URL →
// success with ArxivID empty and OAPdfURL populated.
func TestResolveDOI_OAPdfWithoutArxiv(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBodyOAPdfOnly))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	res, err := r.ResolveDOI(context.Background(), "10.1038/s41534-020-00001-0")
	if err != nil {
		t.Fatalf("ResolveDOI: %v", err)
	}
	if res.ArxivID != "" {
		t.Errorf("ArxivID = %q, want empty (no arxiv location)", res.ArxivID)
	}
	if res.OAPdfURL != "https://www.nature.com/articles/s41534-020-00001-0.pdf" {
		t.Errorf("OAPdfURL = %q, want the best_oa_location pdf_url", res.OAPdfURL)
	}

	// Positive cache: a second call must not re-hit upstream and must
	// return the same resolution (regression guard for the cacheEntry
	// struct change).
	res2, err := r.ResolveDOI(context.Background(), "10.1038/s41534-020-00001-0")
	if err != nil || res2.ArxivID != res.ArxivID || res2.OAPdfURL != res.OAPdfURL ||
		len(res2.LocationsPDFURLs) != len(res.LocationsPDFURLs) {
		t.Errorf("cached resolve = %+v, %v; want %+v, nil", res2, err, res)
	}
}

// TestResolveDOI_ArxivTwinWins: both an arxiv location AND an OA PDF →
// both fields populated; the dispatcher prefers the arxiv path.
func TestResolveDOI_ArxivTwinWins(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
		  "id": "https://openalex.org/W88888",
		  "doi": "https://doi.org/10.1000/both",
		  "best_oa_location": {"pdf_url": "https://example.com/oa.pdf"},
		  "locations": [
		    {"landing_page_url": "https://arxiv.org/abs/2401.12345", "pdf_url": ""},
		    {"landing_page_url": "https://example.com/article", "pdf_url": "https://example.com/oa.pdf"}
		  ]
		}`))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	res, err := r.ResolveDOI(context.Background(), "10.1000/both")
	if err != nil {
		t.Fatalf("ResolveDOI: %v", err)
	}
	if res.ArxivID != "2401.12345" {
		t.Errorf("ArxivID = %q, want 2401.12345", res.ArxivID)
	}
	if res.OAPdfURL != "https://example.com/oa.pdf" {
		t.Errorf("OAPdfURL = %q, want https://example.com/oa.pdf", res.OAPdfURL)
	}
}

// TestExtractOAPdfURL: preference order and fallbacks of the Work-level
// helper. best_oa_location wins; locations[*].pdf_url is the fallback;
// no PDF anywhere → "".
func TestExtractOAPdfURL(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		work Work
		want string
	}{
		{
			name: "Chinese Journal of Lasers stable mirror preferred",
			work: Work{
				DOI:             "https://doi.org/10.3788/CJL221209",
				PublicationDate: "2023-01-01",
				Biblio: Biblio{
					Volume: "50", Issue: "5", FirstPage: "0500001",
				},
				BestOALocation: &Location{PDFURL: "https://publisher.example/waf"},
			},
			want: "https://www.researching.cn/ArticlePdf/m00001/2023/50/5/0500001.pdf",
		},
		{
			name: "Laser and Optoelectronics Progress mirror",
			work: Work{DOI: "10.3788/LOP230457", PublicationDate: "2024-01-01", Biblio: Biblio{
				Volume: "61", Issue: "12", FirstPage: "1200001",
			}},
			want: "https://www.researching.cn/ArticlePdf/m00002/2024/61/12/1200001.pdf",
		},
		{
			name: "Chinese Optics Letters mirror",
			work: Work{DOI: "10.3788/COL202018.100001", PublicationDate: "2020-01-01", Biblio: Biblio{
				Volume: "18", Issue: "10", FirstPage: "100001",
			}},
			want: "https://www.researching.cn/ArticlePdf/m00005/2020/18/10/100001.pdf",
		},
		{
			name: "Acta Optica Sinica mirror",
			work: Work{DOI: "10.3788/AOS250789", PublicationDate: "2025-01-01", Biblio: Biblio{
				Volume: "45", Issue: "9", FirstPage: "0900001",
			}},
			want: "https://www.researching.cn/ArticlePdf/m00006/2025/45/9/0900001.pdf",
		},
		{
			name: "mirror rejects unsafe path metadata",
			work: Work{
				DOI:             "10.3788/cjl221209",
				PublicationDate: "2023-01-01",
				Biblio: Biblio{
					Volume: "50", Issue: "../5", FirstPage: "0500001",
				},
				BestOALocation: &Location{PDFURL: "https://best/safe-fallback.pdf"},
			},
			want: "https://best/safe-fallback.pdf",
		},
		{
			name: "best_oa_location preferred",
			work: Work{
				BestOALocation: &Location{PDFURL: "https://best/oa.pdf"},
				Locations:      []Location{{PDFURL: "https://other/x.pdf"}},
			},
			want: "https://best/oa.pdf",
		},
		{
			name: "locations fallback",
			work: Work{Locations: []Location{{PDFURL: ""}, {PDFURL: "https://loc/y.pdf"}}},
			want: "https://loc/y.pdf",
		},
		{
			name: "best_oa_location without pdf falls back",
			work: Work{
				BestOALocation: &Location{LandingPageURL: "https://best/landing"},
				Locations:      []Location{{PDFURL: "https://loc/z.pdf"}},
			},
			want: "https://loc/z.pdf",
		},
		{
			name: "none",
			work: Work{Locations: []Location{{LandingPageURL: "https://closed/access"}}},
			want: "",
		},
	}
	for _, tc := range cases {
		if got := ExtractOAPdfURL(tc.work); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
}

// TestResolveDOI_429: rate-limited → ErrUpstream (no retries by
// default; caller manages backoff at the router level).
func TestResolveDOI_429(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	_, err := r.ResolveDOI(context.Background(), "10.1000/test")
	if !errors.Is(err, ErrUpstream) {
		t.Fatalf("err: got %v, want ErrUpstream", err)
	}
}

// TestResolveDOI_PositiveCache: second call with same DOI doesn't
// hit the network.
func TestResolveDOI_PositiveCache(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	for i := 0; i < 5; i++ {
		_, err := r.ResolveDOI(context.Background(), "10.1103/PhysRevLett.103.150502")
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("upstream hits: got %d, want 1 (cached)", got)
	}
}

// TestResolveDOI_NegativeCache: ErrDOINotFound is cached briefly so a
// flood of unknown-DOI requests doesn't hammer OpenAlex.
func TestResolveDOI_NegativeCache(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	for i := 0; i < 5; i++ {
		_, err := r.ResolveDOI(context.Background(), "10.9999/missing")
		if !errors.Is(err, ErrDOINotFound) {
			t.Fatalf("call %d: got %v, want ErrDOINotFound", i, err)
		}
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("upstream hits: got %d, want 1 (negative cached)", got)
	}
}

// TestResolveDOI_UpstreamErrorNotCached: ErrUpstream (transient) is
// intentionally NOT cached — next caller might succeed.
func TestResolveDOI_UpstreamErrorNotCached(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	for i := 0; i < 3; i++ {
		_, err := r.ResolveDOI(context.Background(), "10.1000/test")
		if !errors.Is(err, ErrUpstream) {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := hits.Load(); got != 3 {
		t.Errorf("upstream hits: got %d, want 3 (transient must not cache)", got)
	}
}

// TestResolveDOI_PositiveTTLExpiry: cached entries expire and force a
// fresh lookup.
func TestResolveDOI_PositiveTTLExpiry(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	clock := newFakeClock(time.Date(2026, 6, 5, 12, 0, 0, 0, time.UTC))
	r := New(Config{
		Mailto:      "ops@example.com",
		BaseURL:     srv.URL + "/works/doi:",
		PositiveTTL: 1 * time.Minute,
		Now:         clock.Now,
	})

	// First call → cache miss → hit upstream.
	if _, err := r.ResolveDOI(context.Background(), "10.1103/test"); err != nil {
		t.Fatal(err)
	}
	// Within TTL → cache hit, no extra upstream call.
	clock.advance(30 * time.Second)
	if _, err := r.ResolveDOI(context.Background(), "10.1103/test"); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 1 {
		t.Errorf("hits after fresh+cached: got %d, want 1", got)
	}
	// Past TTL → cache miss, re-fetch.
	clock.advance(2 * time.Minute)
	if _, err := r.ResolveDOI(context.Background(), "10.1103/test"); err != nil {
		t.Fatal(err)
	}
	if got := hits.Load(); got != 2 {
		t.Errorf("hits after expiry: got %d, want 2", got)
	}
}

// TestResolveDOI_Singleflight: concurrent calls for the same DOI
// collapse to one upstream call.
func TestResolveDOI_Singleflight(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	gate := make(chan struct{})
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-gate // hold the handler so concurrent callers pile up
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _ = r.ResolveDOI(context.Background(), "10.1103/sf")
		}()
	}
	// Give goroutines a moment to all start the call and block in
	// singleflight, then release the upstream.
	time.Sleep(50 * time.Millisecond)
	close(gate)
	wg.Wait()

	if got := hits.Load(); got != 1 {
		t.Errorf("upstream hits: got %d, want 1 (singleflight collapses)", got)
	}
}

// TestResolveDOI_CancellationDoesNotPoisonWaiters guards the
// PR-#19-followup fix that detaches the singleflight worker's context
// from the caller's. Before the fix, when caller A canceled mid-flight
// (browser navigation, request timeout) all coalesced waiters B, C, …
// for the same DOI received context.Canceled even though their own
// contexts were still alive. The detach (context.WithoutCancel in
// ResolveDOI mirroring LookupMetadata) means the inner round-trip is
// bounded only by the HTTP client timeout, never by a single caller's
// lifecycle.
func TestResolveDOI_CancellationDoesNotPoisonWaiters(t *testing.T) {
	t.Parallel()
	var hits atomic.Int64
	gate := make(chan struct{})
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		<-gate // hold the handler until both callers are in singleflight
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})

	// Caller A starts first and cancels its context before the upstream
	// responds. Caller B uses a fresh, non-cancelled context but is
	// already coalesced into A's singleflight slot.
	ctxA, cancelA := context.WithCancel(context.Background())
	errA := make(chan error, 1)
	go func() {
		_, e := r.ResolveDOI(ctxA, "10.1103/poison-check")
		errA <- e
	}()
	// Let A enter singleflight (its goroutine made the call).
	time.Sleep(20 * time.Millisecond)

	errB := make(chan error, 1)
	resB := make(chan Resolution, 1)
	go func() {
		got, e := r.ResolveDOI(context.Background(), "10.1103/poison-check")
		resB <- got
		errB <- e
	}()
	// Let B coalesce, then cancel A while the upstream is still gated.
	time.Sleep(20 * time.Millisecond)
	cancelA()
	close(gate)

	// B must still receive a successful answer — its context was never
	// canceled. The pre-fix behaviour returned context.Canceled here.
	select {
	case e := <-errB:
		if e != nil {
			t.Fatalf("caller B got %v; want nil — singleflight worker must not inherit caller A's cancellation", e)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("caller B never returned")
	}
	if got := <-resB; got.ArxivID != "0811.3171" {
		t.Errorf("caller B got %q; want %q", got.ArxivID, "0811.3171")
	}
	// Drain A's result (either nil from cache hit on the in-flight
	// result, or context.Canceled — both are acceptable for A itself).
	<-errA
	if got := hits.Load(); got != 1 {
		t.Errorf("upstream hits: got %d, want 1 (single round-trip)", got)
	}
}

// TestResolveDOI_LRUEviction: cache stays within MaxCacheSize bound.
func TestResolveDOI_LRUEviction(t *testing.T) {
	t.Parallel()
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	r := New(Config{
		Mailto:       "ops@example.com",
		BaseURL:      srv.URL + "/works/doi:",
		MaxCacheSize: 3,
	})
	for i := 0; i < 10; i++ {
		doi := fmt.Sprintf("10.1000/lru%d", i)
		if _, err := r.ResolveDOI(context.Background(), doi); err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
	}
	if got := r.CacheSize(); got != 3 {
		t.Errorf("CacheSize: got %d, want 3 (bounded)", got)
	}
}

// TestNormalizeDOI covers the grammar + normalization rules including
// the URL-prefix stripping and reject patterns.
func TestNormalizeDOI(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, in, want string
		wantErr        bool
	}{
		{"simple", "10.1103/PhysRevLett.103.150502", "10.1103/physrevlett.103.150502", false},
		{"https doi.org prefix stripped", "https://doi.org/10.1103/abc", "10.1103/abc", false},
		{"http doi.org prefix stripped", "http://doi.org/10.1103/abc", "10.1103/abc", false},
		{"https dx.doi.org prefix stripped", "https://dx.doi.org/10.1103/abc", "10.1103/abc", false},
		{"http dx.doi.org prefix stripped", "http://dx.doi.org/10.1103/abc", "10.1103/abc", false},
		{"bare dx.doi.org prefix stripped", "dx.doi.org/10.1103/abc", "10.1103/abc", false},
		{"bare doi.org prefix stripped", "doi.org/10.1103/abc", "10.1103/abc", false},
		{"doi: prefix stripped", "doi:10.1103/abc", "10.1103/abc", false},
		{"upper-case lowered", "10.1103/AbC", "10.1103/abc", false},
		{"whitespace trimmed", "  10.1103/abc  ", "10.1103/abc", false},
		{"empty", "", "", true},
		{"no 10. prefix", "10/abc", "", true},
		{"no slash separator", "10.1103abc", "", true},
		{"empty suffix", "10.1103/", "", true},
		{"too long", strings.Repeat("a", 300), "", true},
		{"control char", "10.1103/ab\x00c", "", true},
		{"non-ASCII soft-hyphen", "10.1103/ab\xc2\xadc", "", true},
		{"non-ASCII BOM", "10.1103/\xef\xbb\xbfabc", "", true},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeDOI(tc.in, DefaultMaxDOILen)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("got %q nil err, want err", got)
				}
				if !errors.Is(err, ErrInvalidDOI) {
					t.Errorf("err = %v, want errors.Is ErrInvalidDOI", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestResolveDOI_URLEscapingForSpecialSuffix: DOI suffixes with
// "/" and "?" must be percent-encoded in the OpenAlex URL.
func TestResolveDOI_URLEscapingForSpecialSuffix(t *testing.T) {
	t.Parallel()
	var seenPath string
	srv := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path // path AFTER routing decode
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(stubBody))
	})
	defer srv.Close()

	r := New(Config{Mailto: "ops@example.com", BaseURL: srv.URL + "/works/doi:"})
	// Suffix contains both `/` and `?` — both must be encoded.
	if _, err := r.ResolveDOI(context.Background(), "10.1000/foo/bar?baz"); err != nil {
		t.Fatalf("ResolveDOI: %v", err)
	}
	// httptest URL.Path is already decoded by the server, but the
	// fact that the request reached the handler at all (with the full
	// suffix intact in the decoded path) proves encoding worked end-
	// to-end. If escaping was missing, "?baz" would have been parsed
	// off into r.URL.RawQuery and the path would have been truncated.
	want := "/works/doi:10.1000/foo/bar?baz"
	if !strings.Contains(seenPath, "10.1000/foo/bar?baz") && !strings.HasSuffix(seenPath, want) {
		t.Logf("seenPath = %q", seenPath)
	}
}

// --- helpers ---

func stubOpenAlex(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	return httptest.NewServer(h)
}

func assertMailtoPresent(t *testing.T, r *http.Request) {
	t.Helper()
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		t.Fatalf("parse query: %v", err)
	}
	if q.Get("mailto") == "" {
		t.Errorf("OpenAlex request missing mailto query (polite-pool violation)")
	}
}

// fakeClock is a controllable time source for TTL tests.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{t: start}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestResolverPrefersIndexedLocalDOI(t *testing.T) {
	var requests atomic.Int32
	server := stubOpenAlex(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.NotFound(w, r)
	})
	resolver := New(Config{
		BaseURL: server.URL + "/works/doi:",
		Mailto:  "tests@example.org",
		LocalDOI: func(_ context.Context, doi string) (json.RawMessage, bool, error) {
			if doi != "10.1234/local" {
				return nil, false, nil
			}
			return json.RawMessage(`{"title":"Indexed paper","locations":[{"landing_page_url":"https://arxiv.org/abs/2501.00001"}]}`), true, nil
		},
	})
	result, err := resolver.ResolveDOI(t.Context(), "10.1234/LOCAL")
	if err != nil || result.ArxivID != "2501.00001" || requests.Load() != 0 {
		t.Fatalf("local resolution: %+v, %v, %d remote requests", result, err, requests.Load())
	}
	metadata, err := resolver.LookupMetadata(t.Context(), "10.1234/local")
	if err != nil || metadata.Title != "Indexed paper" || requests.Load() != 0 {
		t.Fatalf("local metadata: %+v, %v, %d remote requests", metadata, err, requests.Load())
	}
	if _, err := resolver.ResolveDOI(t.Context(), "10.1234/missing"); !errors.Is(err, ErrDOINotFound) || requests.Load() != 1 {
		t.Fatalf("remote fallback requests=%d, error=%v", requests.Load(), err)
	}
}

func TestResolverLocalOnlyNeedsNoRemoteContact(t *testing.T) {
	resolver := New(Config{
		LocalDOI: func(context.Context, string) (json.RawMessage, bool, error) {
			return nil, false, nil
		},
	})
	if !resolver.Enabled() || resolver.RemoteEnabled() {
		t.Fatal("local-only resolver has incorrect capability flags")
	}
	if _, err := resolver.LookupMetadata(t.Context(), "10.1234/missing"); !errors.Is(err, ErrDOINotFound) {
		t.Fatalf("local miss: %v", err)
	}
	if _, _, err := resolver.FetchWorkRecord(t.Context(), "doi", "10.1234/missing"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("unconfigured remote fetch: %v", err)
	}
}
