package routes

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"regexp"
	"time"

	"github.com/casbin/casbin/v2"
	"github.com/pocketbase/pocketbase/core"
)

var verifierJobID = regexp.MustCompile("^[0-9a-f]{32}$")

// RegisterVerifier forwards authenticated submissions and owner-scoped lookups to Tools.
func RegisterVerifier(se *core.ServeEvent, enforcer *casbin.Enforcer, socketPath string) {
	if socketPath == "" {
		return
	}
	dialer := &net.Dialer{Timeout: 3 * time.Second}
	client := &http.Client{
		Timeout: 20 * time.Second,
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", socketPath)
		}},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	submit := scopeGuard(enforcer, "verifier", "submit", func(re *core.RequestEvent) error {
		return forwardVerification(re, client, "/jobs")
	})
	status := scopeGuard(enforcer, "verifier", "read", func(re *core.RequestEvent) error {
		id := re.Request.PathValue("id")
		if !verifierJobID.MatchString(id) {
			return re.NotFoundError("Unknown verification job", nil)
		}
		return forwardVerification(re, client, "/jobs/"+id)
	})
	se.Router.POST("/api/verifier/jobs", submit)
	se.Router.GET("/api/verifier/jobs/{id}", status)
}

func forwardVerification(re *core.RequestEvent, client *http.Client, path string) error {
	if re.Auth == nil || re.Auth.Id == "" {
		return re.ForbiddenError("A user identity is required", nil)
	}
	var body []byte
	if re.Request.Method == http.MethodPost {
		const maxBytes = (1 << 20) + (64 << 10)
		var err error
		body, err = io.ReadAll(io.LimitReader(re.Request.Body, maxBytes+1))
		if err != nil {
			return re.BadRequestError("Cannot read verification request", nil)
		}
		if len(body) > maxBytes {
			return re.JSON(http.StatusRequestEntityTooLarge, map[string]string{"error": "source bundle exceeds limit"})
		}
		if !json.Valid(body) {
			return re.BadRequestError("Expected a JSON verification request", nil)
		}
	}
	req, err := http.NewRequestWithContext(re.Request.Context(), re.Request.Method, "http://verifier"+path, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-QAtlas-Subject", re.Auth.Id)
	res, err := client.Do(req)
	if err != nil {
		return re.JSON(http.StatusServiceUnavailable, map[string]string{"error": "verification service unavailable"})
	}
	defer res.Body.Close()
	const maxReply = 256 << 10
	payload, err := io.ReadAll(io.LimitReader(res.Body, maxReply+1))
	if err != nil || len(payload) > maxReply || !json.Valid(payload) || (res.StatusCode >= 300 && res.StatusCode < 400) {
		return re.JSON(http.StatusBadGateway, map[string]string{"error": "invalid verification service response"})
	}
	if value := res.Header.Get("Retry-After"); value != "" && (res.StatusCode == 429 || res.StatusCode == 503) {
		re.Response.Header().Set("Retry-After", value)
	}
	return re.Blob(res.StatusCode, "application/json", payload)
}
