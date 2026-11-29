package proxy

import (
	"net"
	"net/http"
	"time"

	"vgateway/internal/config"
)

// NewTransport builds the one http.Transport shared by every upstream.
// Each field below exists because the default is wrong for a gateway.
func NewTransport(c config.ProxyConfig) *http.Transport {
	dialer := &net.Dialer{Timeout: c.DialTimeout.Std(), KeepAlive: 30 * time.Second}
	return &http.Transport{
		// nil: never honour HTTP_PROXY/HTTPS_PROXY for upstream traffic.
		Proxy:       nil,
		DialContext: dialer.DialContext,

		// The classic gateway bug: MaxIdleConnsPerHost defaults to 2, so under
		// concurrency 32 almost every request closes its connection and dials a
		// new one. Keep enough idle connections to cover real concurrency.
		MaxIdleConnsPerHost: c.MaxIdleConnsPerHost,
		// MaxIdleConns is a global cap across hosts; 0 means "no limit" so it
		// can never silently undercut the per-host setting.
		MaxIdleConns:    0,
		MaxConnsPerHost: c.MaxConnsPerHost,
		IdleConnTimeout: c.IdleConnTimeout.Std(),

		TLSHandshakeTimeout:   c.DialTimeout.Std(),
		ResponseHeaderTimeout: c.ResponseHeaderTimeout.Std(),
		ExpectContinueTimeout: time.Second,

		// If left false, Transport adds "Accept-Encoding: gzip" itself and then
		// transparently decompresses, which changes what the client receives.
		// A gateway must pass bytes through untouched.
		DisableCompression: true,
		ForceAttemptHTTP2:  true, // lets https upstreams use HTTP/2
	}
}
