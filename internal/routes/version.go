package routes

import (
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// MinClientVersion is the oldest CLI line compatible with this API.
// Raise it when retiring a contract, not on each feature release.
const MinClientVersion = "0.38.0"

var legacy038 = regexp.MustCompile(`^0\.38\.[0-9]+(?:rc[0-9]+|-[0-9A-Za-z.-]+)?(?:\+[0-9A-Za-z.-]+)?$`)

// SetVersionHeaders keeps the build separate from the negotiated version.
// Pre-range 0.38 clients compare the latter on preflight AND write responses.
func SetVersionHeaders(w http.Header, r *http.Request, build string) {
	version := build
	major, rest, _ := strings.Cut(build, ".")
	minor, _, _ := strings.Cut(rest, ".")
	n, err := strconv.Atoi(minor)
	if MinClientVersion == "0.38.0" && major == "0" && err == nil && n > 38 && legacy038.MatchString(r.Header.Get("X-Qatlas-Client-Version")) {
		version = MinClientVersion
	}
	w.Add("Vary", "X-Qatlas-Client-Version")
	w.Set("X-Qatlas-Server-Version", version)
	w.Set("X-Qatlas-Server-Build", build)
	w.Set("X-Qatlas-Min-Client-Version", MinClientVersion)
}
