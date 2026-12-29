package pat

import (
	"slices"
	"strings"
	"testing"
)

// TestNewEnforcer confirms the enforcer wires up cleanly and that the
// seeded policy table actually answers Yes/No for the obvious cases.
// Failures here are catastrophic (every write endpoint would 500) so
// keep the assertions painfully literal.
func TestNewEnforcer(t *testing.T) {
	e, err := NewEnforcer()
	if err != nil {
		t.Fatalf("NewEnforcer: %v", err)
	}
	// Direct .Enforce sanity check — bypasses Allows wrapper so we
	// can prove the seeded table is correct independently of the
	// helper's "*" short-circuit logic.
	cases := []struct {
		scope, obj, act string
		want            bool
	}{
		{ScopePapersWrite, "papers", "write", true},
		{ScopePapersWrite, "plugins", "write", false},
		{ScopePapersRead, "papers", "read", true},
		{ScopePapersRead, "papers", "write", false},
		{ScopePluginsRead, "plugins", "read", true},
		{ScopePluginsRead, "papers", "write", false},
		{ScopePapersWrite, "plugins", "read", false},
		{ScopePursuitRead, "pursuit", "read", true},
		{ScopePursuitRead, "pursuit", "write", true},
		{ScopePursuitWrite, "pursuit", "read", true},
		{ScopePursuitWrite, "pursuit", "write", true},
		{ScopePursuitWrite, "pursuit", "admin", false},
		{ScopePursuitWrite, "papers", "write", false},
		{ScopePapersWrite, "pursuit", "write", false},
		{ScopePursuitRead, "papers", "read", false},
		{ScopePapersRead, "pursuit", "read", false},
		{"bogus", "papers", "write", false},
	}
	for _, tc := range cases {
		got, err := e.Enforce(tc.scope, tc.obj, tc.act)
		if err != nil {
			t.Errorf("Enforce(%s,%s,%s): %v", tc.scope, tc.obj, tc.act, err)
			continue
		}
		if got != tc.want {
			t.Errorf("Enforce(%s,%s,%s) = %v, want %v", tc.scope, tc.obj, tc.act, got, tc.want)
		}
	}
}

// TestAllows covers the held-list iteration + master short-circuit
// behavior the wrapper layers on top of the raw enforcer.
func TestAllows(t *testing.T) {
	e, err := NewEnforcer()
	if err != nil {
		t.Fatalf("NewEnforcer: %v", err)
	}

	cases := []struct {
		name     string
		held     []string
		obj, act string
		want     bool
	}{
		// Empty held = always deny (default-deny invariant).
		{"empty held denies", nil, "papers", "read", false},
		{"empty held denies write", nil, "papers", "write", false},

		// Single-scope grants.
		{"papers:write covers papers/write", []string{ScopePapersWrite}, "papers", "write", true},
		{"papers:write does not cover plugins", []string{ScopePapersWrite}, "plugins", "read", false},

		// Write implies read.
		{"papers:write covers papers/read", []string{ScopePapersWrite}, "papers", "read", true},
		{"papers:read does not cover papers/write", []string{ScopePapersRead}, "papers", "write", false},

		// Multiple scopes are OR-ed together.
		{"multi-scope covers union", []string{ScopePapersWrite, ScopePluginsRead}, "plugins", "read", true},
		{"multi-scope still denies uncovered", []string{ScopePapersRead, ScopePluginsRead}, "papers", "write", false},

		// Plugins write is its own resource — gates plugin enable/disable.
		{"plugins:write covers plugins/write", []string{ScopePluginsWrite}, "plugins", "write", true},
		{"papers:write does not cover plugins write", []string{ScopePapersWrite}, "plugins", "write", false},

		// Master wildcard short-circuit (session-token path).
		{"master covers anything", []string{ScopeMaster}, "papers", "write", true},
		{"master covers anything 2", []string{ScopeMaster}, "plugins", "read", true},
		{"master in mixed list still wins", []string{ScopePapersRead, ScopeMaster}, "plugins", "write", true},

		// Unknown scope just doesn't match — it isn't an error, it
		// simply matches no policy. Validation is a separate concern
		// (ValidateScopes), kept out of the hot enforcement path.
		{"unknown scope denies", []string{"bogus:scope"}, "papers", "write", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Allows(e, tc.held, tc.obj, tc.act)
			if err != nil {
				t.Fatalf("Allows: %v", err)
			}
			if got != tc.want {
				t.Errorf("Allows(%v, %s, %s) = %v, want %v", tc.held, tc.obj, tc.act, got, tc.want)
			}
		})
	}
}

// TestAllows_NilEnforcer is a defensive check; wiring code that
// forgets to construct the enforcer must fail fast, not silently
// allow everything.
func TestAllows_NilEnforcer(t *testing.T) {
	_, err := Allows(nil, []string{ScopeMaster}, "papers", "write")
	if err == nil {
		t.Error("Allows with nil enforcer should error")
	}
}

// TestValidateScopes ensures the external-input gate rejects bogus
// scopes and (critically) refuses to grant the master wildcard via
// REST input — that is the only path a malicious caller could try to
// elevate themselves.
func TestValidateScopes(t *testing.T) {
	if err := ValidateScopes(nil); err != nil {
		t.Errorf("empty slice should be valid, got %v", err)
	}
	if err := ValidateScopes([]string{}); err != nil {
		t.Errorf("empty slice should be valid, got %v", err)
	}
	if err := ValidateScopes(AllScopes); err != nil {
		t.Errorf("all canonical scopes should be valid, got %v", err)
	}
	if err := ValidateScopes([]string{ScopePapersWrite, "bogus"}); err == nil {
		t.Error("bogus scope should fail validation")
	}
	if err := ValidateScopes([]string{ScopeMaster}); err == nil {
		t.Error("wildcard must be rejected from user input")
	}
	if err := ValidateScopes([]string{ScopePapersWrite, ScopeMaster}); err == nil {
		t.Error("wildcard mixed with valid scope must still be rejected")
	}
	// Error message should at least hint at what failed (for the
	// SPA's error display).
	err := ValidateScopes([]string{"nonexistent"})
	if err == nil || !strings.Contains(err.Error(), "nonexistent") {
		t.Errorf("error message should reference the bad scope, got %v", err)
	}
}

// TestScopeDescription_Coverage ensures every entry in AllScopes has
// human-readable copy. Drift here means the SPA shows a blank line
// next to a checkbox.
func TestScopeDescription_Coverage(t *testing.T) {
	for _, s := range AllScopes {
		if desc, ok := ScopeDescription[s]; !ok || desc == "" {
			t.Errorf("scope %q missing description", s)
		}
	}
}

func TestExpandPursuitScopes(t *testing.T) {
	for _, tc := range []struct{ in, want []string }{
		{nil, nil},
		{[]string{}, []string{}},
		{[]string{ScopePapersRead, ScopePluginsWrite}, []string{ScopePapersRead, ScopePluginsWrite}},
		{[]string{ScopePursuitWrite, ScopePapersRead, ScopePursuitRead}, []string{ScopePursuitRead, ScopePursuitWrite, ScopePapersRead}},
		{[]string{ScopePapersRead, ScopePursuitRead, ScopePursuitRead}, []string{ScopePapersRead, ScopePursuitRead, ScopePursuitWrite}},
	} {
		original := slices.Clone(tc.in)
		got := ExpandPursuitScopes(tc.in)
		if !slices.Equal(original, tc.in) || !slices.Equal(got, tc.want) || !slices.Equal(ExpandPursuitScopes(got), got) || (got == nil) != (tc.want == nil) {
			t.Errorf("expansion %v -> %v, want %v", original, got, tc.want)
		}
	}
}
