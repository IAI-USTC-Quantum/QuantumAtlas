package routes

import (
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/auth"
	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/pat"

	"github.com/pocketbase/pocketbase/tools/security"
	"github.com/pocketbase/pocketbase/tools/types"
)

const patWhoamiPath = "/api/pat/whoami"

func TestAPI_PAT_Whoami(t *testing.T) {
	h := newPATHarness(t)
	session := h.sessionToken()
	user, err := h.app.FindAuthRecordByEmail(auth.UsersCollection, "test@example.com")
	if err != nil {
		t.Fatal(err)
	}
	user.Set("name", "Pursuit research user")
	if err := h.app.Save(user); err != nil {
		t.Fatal(err)
	}

	mint := func(scopes []string) (id, plaintext string, expiresAt time.Time) {
		t.Helper()
		body, err := json.Marshal(patCreateRequest{
			Name: "token label", ExpiresInDays: 1, Scopes: scopes,
		})
		if err != nil {
			t.Fatal(err)
		}
		status, _, response := h.do(http.MethodPost, "/api/pat", string(body), bearerHeader(session))
		if status != http.StatusOK {
			t.Fatalf("create PAT: HTTP %d", status)
		}
		id, plaintext = asString(response["id"]), asString(response["plaintext"])
		if id == "" || plaintext == "" {
			t.Fatal("mint response missing PAT ID or plaintext")
		}
		rec, err := h.app.FindRecordById(pat.CollectionName, id)
		if err != nil {
			t.Fatal(err)
		}
		return id, plaintext, rec.GetDateTime("expires_at").Time().UTC()
	}

	expectIdentity := func(t *testing.T, headers map[string]string, scopes []string, expiresAt time.Time, source string) {
		t.Helper()
		status, raw, fields := h.do(http.MethodGet, patWhoamiPath, "", headers)
		if status != http.StatusOK {
			t.Fatalf("whoami: HTTP %d, body=%s", status, raw)
		}
		for _, key := range []string{"id", "name", "scopes", "expires_at", "source"} {
			if _, ok := fields[key]; !ok {
				t.Errorf("whoami is missing %q", key)
			}
		}
		if len(fields) != 5 {
			t.Fatal("whoami disclosed fields outside the whitelist")
		}
		var got patWhoamiResponse
		if err := json.Unmarshal(raw, &got); err != nil {
			t.Fatal(err)
		}
		want := patWhoamiResponse{
			ID: user.Id, Name: user.GetString("name"), Scopes: scopes,
			ExpiresAt: expiresAt, Source: source,
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("whoami = %+v, want %+v", got, want)
		}
	}

	t.Run("user PAT with pursuit scope", func(t *testing.T) {
		scopes := []string{pat.ScopePursuitRead, pat.ScopePursuitWrite, pat.ScopePapersRead}
		id, token, expiresAt := mint(scopes)
		expectIdentity(t, bearerHeader(token), scopes, expiresAt, authSourcePAT)

		// Repeated checks also cover the cached verification path.
		for range 3 {
			expectIdentity(t, bearerHeader(token), scopes, expiresAt, authSourcePAT)
		}
		rec, err := h.app.FindRecordById(pat.CollectionName, id)
		if err != nil {
			t.Fatal(err)
		}
		if !rec.GetDateTime("last_used_at").IsZero() {
			t.Fatal("credential introspection updated last_used_at")
		}

		status, _, _ := h.do(http.MethodDelete, "/api/pat/"+id, "", bearerHeader(session))
		if status != http.StatusOK {
			t.Fatalf("revoke PAT: HTTP %d", status)
		}
		status, _, _ = h.do(http.MethodGet, patWhoamiPath, "", bearerHeader(token))
		if status != http.StatusUnauthorized {
			t.Fatalf("revoked PAT: HTTP %d, want 401", status)
		}
	})

	t.Run("user PAT without pursuit scope", func(t *testing.T) {
		scopes := []string{pat.ScopePapersRead}
		_, token, expiresAt := mint(scopes)
		expectIdentity(t, bearerHeader(token), scopes, expiresAt, authSourcePAT)
	})

	t.Run("empty scopes", func(t *testing.T) {
		_, token, expiresAt := mint(nil)
		expectIdentity(t, bearerHeader(token), []string{}, expiresAt, authSourcePAT)
	})

	t.Run("session JWT", func(t *testing.T) {
		claims, err := security.ParseUnverifiedJWT(session)
		if err != nil {
			t.Fatal(err)
		}
		expiry, err := claims.GetExpirationTime()
		if err != nil || expiry == nil {
			t.Fatalf("session expiration: %v", err)
		}
		expectIdentity(t, bearerHeader(session), []string{pat.ScopeMaster}, expiry.Time.UTC(), authSourceSession)
		expectIdentity(t, rawHeader(session), []string{pat.ScopeMaster}, expiry.Time.UTC(), authSourceSession)
	})

	t.Run("expired PAT", func(t *testing.T) {
		id, token, _ := mint([]string{pat.ScopePursuitRead})
		rec, err := h.app.FindRecordById(pat.CollectionName, id)
		if err != nil {
			t.Fatal(err)
		}
		rec.Set("expires_at", types.NowDateTime().Add(-time.Minute))
		if err := h.app.Save(rec); err != nil {
			t.Fatal(err)
		}
		status, _, _ := h.do(http.MethodGet, patWhoamiPath, "", bearerHeader(token))
		if status != http.StatusUnauthorized {
			t.Fatalf("expired PAT: HTTP %d, want 401", status)
		}
	})

	t.Run("deactivated PAT owner", func(t *testing.T) {
		scopes := []string{pat.ScopePursuitRead}
		_, token, expiresAt := mint(scopes)
		expectIdentity(t, bearerHeader(token), []string{pat.ScopePursuitRead, pat.ScopePursuitWrite}, expiresAt, authSourcePAT)
		user.Set(auth.DisabledField, true)
		if err := h.app.Save(user); err != nil {
			t.Fatal(err)
		}
		status, _, _ := h.do(http.MethodGet, patWhoamiPath, "", bearerHeader(token))
		if status != http.StatusUnauthorized {
			t.Fatalf("deactivated owner: HTTP %d, want 401", status)
		}
	})

	t.Run("system PAT", func(t *testing.T) {
		const token = "system-pat-whoami-test-secret"
		system, err := pat.LoadSystemPAT(token, []string{pat.ScopePursuitRead})
		if err != nil {
			t.Fatal(err)
		}
		UseSystemPAT(system)
		t.Cleanup(func() { UseSystemPAT(nil) })
		status, _, response := h.do(http.MethodGet, patWhoamiPath, "", bearerHeader(token))
		if status != http.StatusForbidden || !strings.Contains(asString(response["detail"]), "user identity") {
			t.Fatalf("system PAT: HTTP %d, response=%v", status, response)
		}
	})

	t.Run("anonymous", func(t *testing.T) {
		status, _, _ := h.do(http.MethodGet, patWhoamiPath, "", nil)
		if status != http.StatusUnauthorized {
			t.Fatalf("anonymous: HTTP %d, want 401", status)
		}
	})
}
