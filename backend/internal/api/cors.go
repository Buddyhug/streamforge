package api

import (
	"net/url"
	"strings"
)

var defaultCORSOrigins = []string{
	"http://localhost:3000",
	"http://127.0.0.1:3000",
}

// configuredCORSOrigins keeps the common local development workflow working
// while avoiding a wildcard browser policy when the operator has not opted in.
// Production deployments normally use same-origin requests through Nginx or
// Caddy and therefore do not need CORS at all.
func configuredCORSOrigins(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return append([]string(nil), defaultCORSOrigins...)
	}

	origins := make([]string, 0)
	for _, part := range strings.Split(raw, ",") {
		origin := strings.TrimSpace(part)
		if origin == "*" {
			origins = append(origins, origin)
			continue
		}
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" || parsed.User != nil || (parsed.Path != "" && parsed.Path != "/") || parsed.RawQuery != "" || parsed.Fragment != "" {
			continue
		}
		origins = append(origins, strings.TrimRight(origin, "/"))
	}
	if len(origins) == 0 {
		return append([]string(nil), defaultCORSOrigins...)
	}
	return origins
}
