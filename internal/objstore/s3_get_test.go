package objstore

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestS3StreamingGetSingleRequest(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s", r.Method)
		}
		if r.URL.Path == "/papers/missing" {
			w.WriteHeader(404)
			io.WriteString(w, "<Error><Code>NoSuchKey</Code></Error>")
			return
		}
		w.Header().Set("Last-Modified", "Sun, 06 Nov 1994 08:49:37 GMT")
		w.Header().Set("ETag", `"abc"`)
		w.Header().Set("X-Amz-Meta-Sha256", "testhash")
		io.WriteString(w, "file")
	}))
	defer srv.Close()
	s, err := NewS3Store(srv.URL, "papers", "test", "secret")
	if err != nil {
		t.Fatal(err)
	}
	r, info, err := s.Get(t.Context(), "file")
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	r.Close()
	if err != nil || string(data) != "file" || info.Size != 4 || info.ETag != "abc" || info.Metadata["sha256"] != "testhash" || calls.Load() != 1 {
		t.Fatalf("data=%q info=%+v err=%v calls=%d", data, info, err, calls.Load())
	}
	if _, _, err := s.Get(t.Context(), "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing: %v", err)
	}
}
