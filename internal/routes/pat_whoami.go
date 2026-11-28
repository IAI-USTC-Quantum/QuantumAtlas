package routes

import (
	"net/http"
	"time"

	"github.com/pocketbase/pocketbase/core"
	"github.com/pocketbase/pocketbase/tools/security"
)

type patWhoamiResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Scopes    []string  `json:"scopes"`
	ExpiresAt time.Time `json:"expires_at"` // RFC 3339, UTC
	Source    string    `json:"source" enums:"pat,session"`
}

// patWhoamiHandler reports the identity and grants of the current credential.
// The auth guard for this endpoint skips last_used_at updates so periodic
// gateway revalidation does not count as PAT activity in the audit log.
func patWhoamiHandler(re *core.RequestEvent) error {
	re.Response.Header().Set("Cache-Control", "no-store")
	if re.Auth == nil {
		return re.JSON(http.StatusForbidden, map[string]string{
			"detail": "system PATs are not bound to a user identity",
		})
	}

	source, _ := re.Get(authSourceKey).(string)
	scopes, _ := re.Get(authScopesKey).([]string)
	expiresAt, _ := re.Get(authExpiresAtKey).(time.Time)
	if source == authSourceSession {
		// PocketBase has already verified this JWT. Read the exp claim
		// from the same header, which PocketBase also accepts without Bearer.
		token := bearerToken(re)
		if token == "" {
			token = re.Request.Header.Get("Authorization")
		}
		claims, err := security.ParseUnverifiedJWT(token)
		expiry, expiryErr := claims.GetExpirationTime()
		if err != nil || expiryErr != nil || expiry == nil {
			return re.JSON(http.StatusUnauthorized, map[string]string{
				"detail": "session token has no valid expiration",
			})
		}
		expiresAt = expiry.Time
	}

	return re.JSON(http.StatusOK, patWhoamiResponse{
		ID:        re.Auth.Id,
		Name:      re.Auth.GetString("name"),
		Scopes:    append([]string{}, scopes...),
		ExpiresAt: expiresAt.UTC(),
		Source:    source,
	})
}
