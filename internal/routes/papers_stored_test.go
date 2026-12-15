package routes

import (
	"context"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/config"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/objstore"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/paperbundle"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/registry"
	"github.com/pocketbase/pocketbase/core"
)

type storedFixture struct {
	*readTestCatalog
	abstract string
	assets   []registry.Asset
}

func (c *storedFixture) PaperAbstract(context.Context, string) (string, error) {
	return c.abstract, nil
}

func (c *storedFixture) GetWithAssets(ctx context.Context, id string) (*registry.PaperDetail, bool, error) {
	d, found, err := c.readTestCatalog.GetWithAssets(ctx, id)
	d.Assets = c.assets
	return d, found, err
}

// No write, list, or stat methods. A test panics if the handler calls one.
type memberOnly struct {
	objstore.Store
	real  objstore.Store
	reads []string
}

func (s *memberOnly) Get(ctx context.Context, key string) (io.ReadCloser, objstore.ObjectInfo, error) {
	if strings.HasSuffix(key, ".pdf") {
		panic("stored derivative read the PDF")
	}
	s.reads = append(s.reads, key)
	return s.real.Get(ctx, key)
}

func testStored(t *testing.T, c *storedFixture, s objstore.Store, on bool, q string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return readRouteRequest(t, "/api/papers/stored?"+q, func(re *core.RequestEvent) error {
		return paperStoredHandler(re, &config.Config{PaperAccessEnabled: on}, s, c)
	})
}

func TestStoredReadsOnlySelectedMember(t *testing.T) {
	c, real, b := newReadingFixture(t)
	cat := &storedFixture{readTestCatalog: c, abstract: "Stored abstract."}
	s := &memberOnly{real: real}
	rec, body := testStored(t, cat, nil, false, "id=2501.09999&format=abstract")
	if rec.Code != 200 || body["abstract"] != cat.abstract || body["scope"] != "work" {
		t.Fatalf("%d %+v", rec.Code, body)
	}
	rec, body = testStored(t, cat, s, true, "id="+readTestPaper+"&format=json&describe=1")
	if rec.Code != 200 || body["artifact_sha256"] != b.ArtifactSha256 || body["revision_id"] != b.RevisionID || body["source_id"] != readTestSource || len(s.reads) != 0 {
		t.Fatalf("%d %+v", rec.Code, body)
	}
	rec, _ = testStored(t, cat, s, true, "id="+readTestPaper+"&format=json&revision="+b.RevisionID+"&source_id="+b.SourceID)
	if rec.Code != 200 || paperbundle.SHA256(rec.Body.Bytes()) != b.ArtifactSha256 || len(s.reads) != 2 || s.reads[1] != b.ObjstoreKey {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, s.reads)
	}
	rec, _ = testStored(t, cat, s, true, "id=2501.09999v2&format=md")
	if rec.Code != 200 || rec.Body.String() != "original parser markdown" || len(s.reads) != 4 || c.readyCalls != 0 {
		t.Fatalf("%d %s %v", rec.Code, rec.Body, s.reads)
	}
	if _, err := real.Put(t.Context(), s.reads[3], strings.NewReader("bad"), 3, "text/markdown"); err != nil {
		t.Fatal(err)
	}
	rec, _ = testStored(t, cat, s, true, "id="+readTestPaper+"&format=md")
	if rec.Code != 422 {
		t.Fatalf("corrupt member returned %d", rec.Code)
	}
}

func TestStoredMissNeverAcquiresOrSubstitutes(t *testing.T) {
	c, real, b := newReadingFixture(t)
	cat := &storedFixture{readTestCatalog: c}
	s := &memberOnly{real: real}
	for _, tt := range []struct {
		query  string
		status int
	}{
		{"format=md&version=v1", 404}, {"format=json&source_id=src_other", 404}, {"format=json&source_id=other&revision=" + b.RevisionID, 409},
		{"format=md&revision=pr_unknown", 404}, {"format=abstract", 404}, {"format=md&version=v2&version=v1", 400}, {"format=md&verison=v1", 400}, {"format=json&legacy=1", 400}, {"format=pdf", 400},
	} {
		rec, _ := testStored(t, cat, s, true, "id="+readTestPaper+"&"+tt.query)
		if rec.Code != tt.status {
			t.Fatalf("%s: %d %s", tt.query, rec.Code, rec.Body)
		}
	}
	rec, _ := testStored(t, cat, s, false, "id="+readTestPaper+"&format=md")
	if rec.Code != 404 {
		t.Fatal("access gate ignored")
	}
	cat.assets = []registry.Asset{{Source: "arxiv", ArxivVersion: 3, PDFPath: "2501/2501.09999v3.pdf", MinerUMDPath: "2501/2501.09999v3.md"}}
	rec, _ = testStored(t, cat, s, true, "id="+readTestPaper+"&format=md")
	if rec.Code != 404 || len(s.reads) > 0 {
		t.Fatal("served stale revision or read another asset", rec.Code, s.reads)
	}
	if _, err := real.Put(t.Context(), "markdown/2501/2501.09999v3.md", strings.NewReader("old"), 3, "text/markdown"); err != nil {
		t.Fatal(err)
	}
	rec, _ = testStored(t, cat, s, true, "id="+readTestPaper+"&format=md&legacy=1")
	if rec.Code != 200 || rec.Header().Get("X-QAtlas-Legacy") != "unverified" || rec.Body.String() != "old" {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	cat.assets[0].MinerUMDPath = "../another.md"
	rec, _ = testStored(t, cat, s, true, "id="+readTestPaper+"&format=md&legacy=1")
	if rec.Code != 422 || len(s.reads) != 1 {
		t.Fatal("unsafe legacy path")
	}
}

type slowStoredMember struct {
	objstore.Store
	deadlines []time.Duration
}

func (s *slowStoredMember) Get(ctx context.Context, key string) (io.ReadCloser, objstore.ObjectInfo, error) {
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < 30*time.Second {
		return nil, objstore.ObjectInfo{}, context.DeadlineExceeded
	}
	s.deadlines = append(s.deadlines, time.Until(deadline))
	return s.Store.Get(ctx, key)
}

func TestStoredManifestAndMemberUseContentBudget(t *testing.T) {
	c, real, _ := newReadingFixture(t)
	cat := &storedFixture{readTestCatalog: c}
	for _, kind := range []string{"json", "md"} {
		t.Run(kind, func(t *testing.T) {
			s := &slowStoredMember{Store: &memberOnly{real: real}}
			rec, _ := testStored(t, cat, s, true, "id="+readTestPaper+"&format="+kind)
			if rec.Code != 200 || len(s.deadlines) != 2 {
				t.Fatalf("compound read: status=%d budgets=%v", rec.Code, s.deadlines)
			}
			if s.deadlines[0] > objstore.ContentTimeout || s.deadlines[1] > s.deadlines[0] {
				t.Fatalf("reads must share one bounded deadline: %v", s.deadlines)
			}
		})
	}
}

func TestStoredContentHonorsCallerDeadline(t *testing.T) {
	c, real, _ := newReadingFixture(t)
	cat := &storedFixture{readTestCatalog: c}
	s := &slowStoredMember{Store: &memberOnly{real: real}}
	rec, body := readRouteRequest(t, "/api/papers/stored?id="+readTestPaper+"&format=json", func(re *core.RequestEvent) error {
		ctx, cancel := context.WithTimeout(re.Request.Context(), time.Second)
		defer cancel()
		re.Request = re.Request.WithContext(ctx)
		return paperStoredHandler(re, &config.Config{PaperAccessEnabled: true}, s, cat)
	})
	if rec.Code != 503 || body["code"] != "asset_store_unavailable" || len(s.deadlines) > 0 {
		t.Fatalf("caller deadline ignored or timeout treated as missing: %d %+v", rec.Code, body)
	}
}
