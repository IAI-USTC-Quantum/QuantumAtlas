package routes

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestVerifierScopesAndOwnerForwarding(t *testing.T) {
	// Keep the AF_UNIX address below the platform length limit.
	dir, err := os.MkdirTemp(os.Getenv("TMPDIR"), "vg")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "v")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	seen := make(chan http.Header, 4)
	backend := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seen <- r.Header.Clone()
		w.WriteHeader(202)
		fmt.Fprint(w, `{"id":"job"}`)
	})}
	go backend.Serve(l)
	t.Cleanup(func() { backend.Close() })
	h := newPATHarnessWithVerifier(t, path)
	endpoint := "/api/verifier/jobs"
	if code, _, _ := h.do("POST", endpoint, `{}`, nil); code != 401 {
		t.Fatalf("anonymous = %d", code)
	}
	token := func(scope string) map[string]string {
		code, _, data := h.do("POST", "/api/pat", fmt.Sprintf(`{"name":"verifier","expires_in_days":1,"scopes":[%q]}`, scope), rawHeader(h.sessionToken()))
		if code != 201 && code != 200 {
			t.Fatalf("token mint = %d, %v", code, data["detail"])
		}
		return bearerHeader(asString(data["plaintext"]))
	}
	if code, _, _ := h.do("POST", endpoint, `{}`, token("papers:write")); code != 403 {
		t.Fatalf("paper-only PAT = %d", code)
	}
	readOnly := token("verifier:read")
	if code, _, _ := h.do("POST", endpoint, `{}`, readOnly); code != 403 {
		t.Fatalf("read-only submit = %d", code)
	}
	access := token("verifier:submit")
	access["X-QAtlas-Subject"] = "other-account"
	if code, _, _ := h.do("POST", endpoint, `{"files":{}}`, access); code != 202 {
		t.Fatalf("submit = %d", code)
	}
	headers := <-seen
	user, err := h.app.FindAuthRecordByEmail("users", "test@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if headers.Get("X-QAtlas-Subject") != user.Id || headers.Get("Authorization") != "" {
		t.Fatal("gateway did not isolate the authenticated subject")
	}
	if code, _, _ := h.do("GET", endpoint+"/0123456789abcdef0123456789abcdef", "", readOnly); code != 202 {
		t.Fatalf("read = %d", code)
	}
}
