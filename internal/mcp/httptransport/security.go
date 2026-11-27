package httptransport

import (
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func securityMiddleware(cfg Config, next http.Handler) http.Handler {
	cfg.ApplyDefaults()
	allowedHosts := cfg.allowedHostSet()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		nw := &noStoreWriter{ResponseWriter: w}
		setNoCache(nw)
		if !hostAllowed(r.Host, allowedHosts, cfg.Port) {
			http.Error(nw, "invalid host", http.StatusBadRequest)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			if !originAllowed(origin, cfg) {
				http.Error(nw, "invalid origin", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(nw, r)
		setNoCache(nw)
	})
}

// noStoreWriter keeps Cache-Control on JSON and SSE responses, including
// writes that flush before WriteHeader.
type noStoreWriter struct {
	http.ResponseWriter
}

func (w *noStoreWriter) WriteHeader(code int) {
	setNoCache(w.ResponseWriter)
	w.ResponseWriter.WriteHeader(code)
}

func (w *noStoreWriter) Write(b []byte) (int, error) {
	setNoCache(w.ResponseWriter)
	return w.ResponseWriter.Write(b)
}

func (w *noStoreWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func setNoCache(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
}

func (c Config) allowedHostSet() map[string]struct{} {
	c.ApplyDefaults()
	port := strconv.Itoa(c.Port)
	out := map[string]struct{}{
		"127.0.0.1":                        {},
		"localhost":                        {},
		net.JoinHostPort("127.0.0.1", port):  {},
		net.JoinHostPort("localhost", port): {},
	}
	addHost := func(host string) {
		host = strings.ToLower(strings.TrimSpace(host))
		if host == "" {
			return
		}
		host = strings.TrimSuffix(host, ".")
		out[host] = struct{}{}
		out[net.JoinHostPort(host, "443")] = struct{}{}
	}
	addHost(c.PublicHTTPSHost)
	for _, h := range c.ExtraAllowedHosts {
		addHost(h)
	}
	return out
}

func hostAllowed(host string, allowed map[string]struct{}, port int) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	if _, ok := allowed[host]; ok {
		return true
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		if _, ok := allowed[h]; ok {
			return true
		}
		if _, ok := allowed[net.JoinHostPort(h, strconv.Itoa(port))]; ok {
			return true
		}
	}
	return false
}

func originAllowed(origin string, cfg Config) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	if host == "127.0.0.1" || host == "localhost" {
		return scheme == "http"
	}
	if cfg.PublicHTTPSHost != "" && host == strings.ToLower(strings.TrimSpace(cfg.PublicHTTPSHost)) {
		return scheme == "https"
	}
	for _, h := range cfg.ExtraAllowedHosts {
		if host == strings.ToLower(strings.TrimSpace(h)) {
			return scheme == "https"
		}
	}
	return false
}