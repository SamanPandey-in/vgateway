package proxy

import (
	"net/http"
	"path"
	"strings"
)

// sanitize makes r.URL.Path safe to route on and forward. It returns false if
// the request must be rejected with 400.
//
// Why this matters: if the gateway routes on "/public/../admin" but the
// upstream normalises it to "/admin", a request slips past every per-route
// rule (auth, rate limits) attached to /admin. The gateway must decide on the
// same path the upstream will act on, so we normalise first and forward the
// normalised path.
func sanitize(r *http.Request) bool {
	u := r.URL
	p := u.Path
	if p == "" || p[0] != '/' { // e.g. "OPTIONS *" or absolute-form oddities
		return false
	}
	if strings.IndexByte(p, 0) >= 0 {
		return false
	}
	// Encoded slashes and backslashes are decoded differently by different
	// servers. Reject instead of guessing.
	if raw := u.RawPath; raw != "" {
		l := strings.ToLower(raw)
		if strings.Contains(l, "%2f") || strings.Contains(l, "%5c") {
			return false
		}
	}
	if needsClean(p) {
		c := path.Clean(p)
		if strings.HasSuffix(p, "/") && c != "/" {
			c += "/"
		}
		u.Path, u.RawPath = c, ""
	}
	return true
}

func needsClean(p string) bool {
	return strings.Contains(p, "//") || strings.Contains(p, "/./") || strings.Contains(p, "/../") ||
		strings.HasSuffix(p, "/.") || strings.HasSuffix(p, "/..")
}

// stripPrefix removes the matched route prefix and guarantees a leading "/".
func stripPrefix(p, prefix string) string {
	if prefix == "/" {
		return p
	}
	p = strings.TrimPrefix(p, prefix)
	if p == "" || p[0] != '/' {
		p = "/" + p
	}
	return p
}
