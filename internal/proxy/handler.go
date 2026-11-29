// Package proxy is the gateway data path: sanitize, route, limit, forward.
package proxy

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"sync/atomic"
	"time"

	"vgateway/internal/config"
	"vgateway/internal/router"
)

// upstream is one backend with its own pre-built ReverseProxy. Building them at
// startup means the hot path never parses URLs or allocates a proxy.
type upstream struct {
	target *url.URL
	proxy  *httputil.ReverseProxy
}

type route struct {
	prefix  string
	ups     []*upstream
	next    atomic.Uint64
	timeout time.Duration
}

// pick is a plain round robin. Module 5 replaces it with real strategies.
func (rt *route) pick() *upstream {
	if len(rt.ups) == 1 {
		return rt.ups[0]
	}
	return rt.ups[(rt.next.Add(1)-1)%uint64(len(rt.ups))]
}

type Handler struct {
	routes  *router.Router[*route]
	maxBody int64
}

// New builds the handler from a validated config.
func New(cfg config.Config, log *slog.Logger) (*Handler, error) {
	tr := NewTransport(cfg.Proxy)
	pool := newBufferPool(32 << 10)
	rt := router.New[*route]()

	for _, rc := range cfg.Routes {
		prefix, err := router.Normalize(rc.Path)
		if err != nil {
			return nil, err
		}
		r := &route{prefix: prefix, timeout: cfg.Proxy.UpstreamTimeout.Std()}
		if rc.Timeout > 0 {
			r.timeout = rc.Timeout.Std()
		}
		for _, raw := range rc.Upstreams {
			target, err := url.Parse(raw)
			if err != nil {
				return nil, fmt.Errorf("route %s: %w", rc.Path, err)
			}
			r.ups = append(r.ups, &upstream{target: target, proxy: newReverseProxy(rc, prefix, target, tr, pool, log)})
		}
		if err := rt.Insert(prefix, r); err != nil {
			return nil, err
		}
	}
	return &Handler{routes: rt, maxBody: cfg.Proxy.MaxRequestBodyBytes}, nil
}

func newReverseProxy(rc config.Route, prefix string, target *url.URL, tr http.RoundTripper, pool *bufferPool, log *slog.Logger) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{
		Transport:  tr,
		BufferPool: pool,
		ErrorLog:   slog.NewLogLogger(log.Handler(), slog.LevelWarn),

		// Rewrite (not the older Director) runs after hop-by-hop headers and any
		// Forwarded / X-Forwarded-* headers from the client have been removed,
		// so a client cannot spoof its own IP through them.
		Rewrite: func(pr *httputil.ProxyRequest) {
			if rc.StripPrefix {
				pr.Out.URL.Path = stripPrefix(pr.Out.URL.Path, prefix)
				pr.Out.URL.RawPath = ""
			}
			pr.SetURL(target) // joins target.Path + path, sets Host to the target's
			pr.SetXForwarded()
			if rc.PreserveHost {
				pr.Out.Host = pr.In.Host
			}
		},

		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			status, code := classify(err)
			lvl := slog.LevelWarn
			if status == statusClientClosed {
				lvl = slog.LevelDebug
			}
			log.Log(r.Context(), lvl, "proxy error", "route", prefix, "upstream", target.Host,
				"status", status, "error", err)
			writeError(w, status, code)
		},
	}
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !sanitize(r) {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	rt, _, ok := h.routes.Lookup(r.URL.Path)
	if !ok {
		writeError(w, http.StatusNotFound, "no_route")
		return
	}

	if h.maxBody > 0 && r.Body != nil && r.Body != http.NoBody {
		// Fast path: an honest Content-Length is rejected before reading a byte.
		if r.ContentLength > h.maxBody {
			writeError(w, http.StatusRequestEntityTooLarge, "payload_too_large")
			return
		}
		// Chunked or lying clients are caught while streaming, on real bytes.
		r.Body = http.MaxBytesReader(w, r.Body, h.maxBody)
	}

	if rt.timeout > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), rt.timeout)
		defer cancel()
		r = r.WithContext(ctx)
	}

	rt.pick().proxy.ServeHTTP(w, r)
}
