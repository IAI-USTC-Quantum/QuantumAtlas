package routes

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/IAI-USTC-Quantum/QuantumAtlas/internal/pat"
)

func TestPursuitDeviceLogin(t *testing.T) {
	h := newDeviceHarness(t)
	session := rawHeader(h.sessionToken())
	pair := []string{pat.ScopePursuitRead, pat.ScopePursuitWrite}
	for _, tc := range []struct {
		name                    string
		initial, override, want []string
	}{
		{"both", pair, nil, pair},
		{"legacy read only", []string{pat.ScopePursuitRead}, nil, pair},
		{"write only", []string{pat.ScopePursuitWrite}, nil, pair},
		{"select write on approval", nil, []string{pat.ScopePursuitWrite}, pair},
		{"clear both", pair, []string{}, []string{}},
		{"unrelated grant", pair, []string{pat.ScopePapersRead}, []string{pat.ScopePapersRead}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dc := h.startFlow("pursuit-cli", tc.initial, 7)
			uc := h.userCodeForDevice(dc)
			status, raw, _ := h.do(http.MethodGet, "/api/oauth/device/code?user_code="+uc, "", session)
			var lookup oauthDeviceLookupResponse
			if status != 200 || json.Unmarshal(raw, &lookup) != nil {
				t.Fatalf("lookup: HTTP %d", status)
			}
			for _, s := range pair {
				if !slices.Contains(lookup.AvailableScopes, s) || !strings.Contains(lookup.ScopeDescriptions[s], "Read and write") {
					t.Fatalf("missing grant or incorrect description for %s", s)
				}
			}
			if len(tc.initial) > 0 && !slices.Equal(lookup.Scopes, pair) {
				t.Fatalf("preselected %v, want %v", lookup.Scopes, pair)
			}
			approval := map[string]any{"user_code": uc}
			if tc.override != nil {
				approval["scopes"] = tc.override
			}
			data, err := json.Marshal(approval)
			if err != nil {
				t.Fatal(err)
			}
			status, raw, _ = h.do(http.MethodPost, "/api/oauth/device/approve", string(data), session)
			var approved struct{ Scopes []string }
			if status != 200 || json.Unmarshal(raw, &approved) != nil || !slices.Equal(approved.Scopes, tc.want) {
				t.Fatalf("approve: HTTP %d, scopes %v", status, approved.Scopes)
			}
			h.clearPollWindow(dc)
			status, raw, _ = h.do(http.MethodPost, "/api/oauth/device/token", `{"device_code":"`+dc+`"}`, nil)
			var issued oauthDeviceTokenResponse
			if status != 200 || json.Unmarshal(raw, &issued) != nil || !slices.Equal(issued.Scopes, tc.want) {
				t.Fatalf("token: HTTP %d, scopes %v", status, issued.Scopes)
			}
			status, raw, _ = h.do(http.MethodGet, patWhoamiPath, "", bearerHeader(issued.Plaintext))
			var identity patWhoamiResponse
			if status != 200 || json.Unmarshal(raw, &identity) != nil || identity.Source != authSourcePAT || !slices.Equal(identity.Scopes, tc.want) {
				t.Fatalf("whoami: HTTP %d, scopes %v", status, identity.Scopes)
			}
			status, _, _ = h.do(http.MethodPost, "/__test_scoped", "{}", bearerHeader(issued.Plaintext))
			if status != http.StatusForbidden {
				t.Fatalf("unexpected paper write access: HTTP %d", status)
			}
		})
	}
}

func TestPursuitWebAndExistingTokens(t *testing.T) {
	h := newPATHarness(t)
	session := rawHeader(h.sessionToken())
	pair := []string{pat.ScopePursuitRead, pat.ScopePursuitWrite}
	status, raw, _ := h.do(http.MethodGet, "/api/pat/scopes", "", nil)
	var picker struct {
		Scopes []struct{ Name, Description string }
	}
	if status != 200 || json.Unmarshal(raw, &picker) != nil {
		t.Fatal("cannot load web picker")
	}
	for _, s := range pair {
		found := false
		for _, entry := range picker.Scopes {
			if entry.Name == s && strings.Contains(entry.Description, "Read and write") {
				found = true
			}
		}
		if !found {
			t.Fatalf("%s unavailable in web picker", s)
		}
		payload := `{"name":"member","scopes":["` + s + `"],"expires_in_days":1}`
		status, raw, _ = h.do(http.MethodPost, "/api/pat", payload, session)
		var issued patCreateResponse
		if status != 200 || json.Unmarshal(raw, &issued) != nil || !slices.Equal(issued.Scopes, pair) {
			t.Fatalf("create: HTTP %d, scopes %v", status, issued.Scopes)
		}
		rec, err := h.app.FindRecordById(pat.CollectionName, issued.ID)
		if err != nil {
			t.Fatal(err)
		}
		// Reproduce a single-name token issued before the change without reissuing it.
		old := `["` + s + `"]`
		rec.Set("scopes", old)
		if err := h.app.Save(rec); err != nil {
			t.Fatal(err)
		}
		status, raw, _ = h.do(http.MethodGet, patWhoamiPath, "", bearerHeader(issued.Plaintext))
		var me patWhoamiResponse
		if status != 200 || json.Unmarshal(raw, &me) != nil || !slices.Equal(me.Scopes, pair) {
			t.Fatalf("legacy token: HTTP %d, scopes %v", status, me.Scopes)
		}
		status, raw, _ = h.do(http.MethodGet, "/api/pat", "", session)
		var list struct{ Tokens []patSummary }
		if status != 200 || json.Unmarshal(raw, &list) != nil || !slices.ContainsFunc(list.Tokens, func(tok patSummary) bool { return tok.ID == issued.ID && slices.Equal(tok.Scopes, pair) }) {
			t.Fatalf("effective scopes missing from PAT list: HTTP %d", status)
		}
		rec, err = h.app.FindRecordById(pat.CollectionName, issued.ID)
		if err != nil || rec.GetString("scopes") != old {
			t.Fatal("read changed stored grant")
		}
	}
}
