// package config loads, defaults and validates the gateway configuration
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Duration is a time.Duration that reads human strings like "5s" or "250ms"
// from TOML and YAML (both call UnmarshalText).
type Duration time.Duration

func (d *Duration) UnmarshalText(b []byte) error {
	v, err := time.ParseDuration(string(b))
	if err != nil {
		return fmt.Errorf("invalid duration %q: %w", b, err)
	}
	*d = Duration(v)
	return nil
}

func (d *Duration) MarshalText() ([]byte, error) {
	return []byte(time.Duration(*d).String()), nil
}

func (d Duration) Std() time.Duration { return time.Duration(d) }

// Config is the root of the configuration tree. Every later module adds one section here
// nothing else in the codebase parses files
type Config struct {
	Server ServerConfig `toml:"server" yaml:"server"`
	Log    LogConfig    `toml:"log"    yaml:"log"`
	Proxy  ProxyConfig  `toml:"proxy"  yaml:"proxy"`
	Routes []Route      `toml:"routes" yaml:"routes"`
}

type ServerConfig struct {
	Host              string   `toml:"host" yaml:"host"`
	Port              int      `toml:"port" yaml:"port"`
	ReadHeaderTimeout Duration `toml:"read_header_timeout" yaml:"read_header_timeout"` // how long the server waits for the client to send HTTP headers
	ReadTimeout       Duration `toml:"read_timeout" yaml:"read_timeout"`               // max time allowed to read the entire HTTP request, including its body
	WriteTimeout      Duration `toml:"write_timeout" yaml:"write_timeout"`             // max time allowed to write the entire HTTP response to the client
	IdleTimeout       Duration `toml:"idle_timeout" yaml:"idle_timeout"`               // How long an idle keep-alive connection can remain open
	ShutdownTimeout   Duration `toml:"shutdown_timeout" yaml:"shutdown_timeout"`       // greaceful shutdown timeout
}

type LogConfig struct {
	Level  string `toml:"level" yaml:"level"`   // debug | info | warn | error
	Format string `toml:"format" yaml:"format"` // json | text
}

// ProxyConfig tunes the connection pool to upstreams and the limits applied
// to proxied requests. These are the knobs that decide throughput (Module 2).
type ProxyConfig struct {
	DialTimeout           Duration `toml:"dial_timeout"             yaml:"dial_timeout"`
	ResponseHeaderTimeout Duration `toml:"response_header_timeout"  yaml:"response_header_timeout"`
	IdleConnTimeout       Duration `toml:"idle_conn_timeout"        yaml:"idle_conn_timeout"`
	MaxIdleConnsPerHost   int      `toml:"max_idle_conns_per_host"  yaml:"max_idle_conns_per_host"`
	MaxConnsPerHost       int      `toml:"max_conns_per_host"       yaml:"max_conns_per_host"`     // 0 = unlimited
	UpstreamTimeout       Duration `toml:"upstream_timeout"         yaml:"upstream_timeout"`       // total, 0 = none
	MaxRequestBodyBytes   int64    `toml:"max_request_body_bytes"   yaml:"max_request_body_bytes"` // 0 = unlimited
}

type Route struct {
	Path         string   `toml:"path"          yaml:"path"`
	Upstreams    []string `toml:"upstreams"     yaml:"upstreams"`
	StripPrefix  bool     `toml:"strip_prefix"  yaml:"strip_prefix"`  // drop Path before forwarding
	PreserveHost bool     `toml:"preserve_host" yaml:"preserve_host"` // send client's Host, not upstream's
	Timeout      Duration `toml:"timeout"       yaml:"timeout"`       // overrides proxy.upstream_timeout when > 0
}

// Addr returns host:port for net.Listen.
func (s ServerConfig) Addr() string { return fmt.Sprintf("%s:%d", s.Host, s.Port) }

// Default returns a config that is valid on its own. Files only override it.
func Default() Config {
	return Config{
		Server: ServerConfig{
			Host:              "0.0.0.0",
			Port:              8080,
			ReadHeaderTimeout: Duration(5 * time.Second),
			ReadTimeout:       Duration(30 * time.Second),
			WriteTimeout:      Duration(30 * time.Second),
			IdleTimeout:       Duration(120 * time.Second),
			ShutdownTimeout:   Duration(15 * time.Second),
		},
		Log: LogConfig{Level: "info", Format: "json"},
		Proxy: ProxyConfig{
			DialTimeout:           Duration(3 * time.Second),
			ResponseHeaderTimeout: Duration(30 * time.Second),
			IdleConnTimeout:       Duration(90 * time.Second),
			MaxIdleConnsPerHost:   256,
			UpstreamTimeout:       Duration(30 * time.Second),
			MaxRequestBodyBytes:   10 << 20,
		},
	}
}

// Validate reports every problem at once, so a bad file is fixed in one pass
func (c Config) Validate() error {
	var errs []error
	add := func(format string, a ...any) { errs = append(errs, fmt.Errorf(format, a...)) }

	if c.Server.Port < 0 || c.Server.Port > 65535 {
		add("server.port: %d is out of range 0-65535", c.Server.Port)
	}

	for name, d := range map[string]Duration{
		"server.read_header_timeout": c.Server.ReadHeaderTimeout,
		"server.read_timeout":        c.Server.ReadTimeout,
		"server.write_timeout":       c.Server.WriteTimeout,
		"server.idle_timeout":        c.Server.IdleTimeout,
		"server.shutdown_timeout":    c.Server.ShutdownTimeout,
	} {
		if d < 0 {
			add("%s: must not be negative", name)
		}
	}

	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		add("log.level: %q must be one of debug, info, warn, error", c.Log.Level)
	}
	switch c.Log.Format {
	case "json", "text":
	default:
		add("log.format: %q must be json or text", c.Log.Format)
	}

	for name, d := range map[string]Duration{
		"proxy.dial_timeout":            c.Proxy.DialTimeout,
		"proxy.response_header_timeout": c.Proxy.ResponseHeaderTimeout,
		"proxy.idle_conn_timeout":       c.Proxy.IdleConnTimeout,
		"proxy.upstream_timeout":        c.Proxy.UpstreamTimeout,
	} {
		if d < 0 {
			add("%s: must not be negative", name)
		}
	}
	if c.Proxy.MaxIdleConnsPerHost < 1 {
		add("proxy.max_idle_conns_per_host: %d must be at least 1 (Go's default of 2 throttles a gateway)", c.Proxy.MaxIdleConnsPerHost)
	}
	if c.Proxy.MaxConnsPerHost < 0 {
		add("proxy.max_conns_per_host: must not be negative")
	}
	if c.Proxy.MaxRequestBodyBytes < 0 {
		add("proxy.max_request_body_bytes: must not be negative")
	}
	// A proxied request that may run longer than the server's write timeout would
	// be cut off by the server first, so reject that combination up front.
	if ww := c.Server.WriteTimeout; ww > 0 && c.Proxy.UpstreamTimeout > ww {
		add("proxy.upstream_timeout (%s) exceeds server.write_timeout (%s)", time.Duration(c.Proxy.UpstreamTimeout), time.Duration(ww))
	}

	// handling duplicate entries for a route
	seen := map[string]bool{}
	for i, r := range c.Routes {
		if !strings.HasPrefix(r.Path, "/") {
			add("routes[%d].path: %q must start with /", i, r.Path)
		}
		if seen[r.Path] {
			add("routes[%d].path: %q is defined twice", i, r.Path)
		}
		seen[r.Path] = true
		if r.Timeout < 0 {
			add("routes[%d].timeout: must not be negative", i)
		}
		if ww := c.Server.WriteTimeout; ww > 0 && r.Timeout > ww {
			add("routes[%d].timeout (%s) exceeds server.write_timeout (%s)", i, time.Duration(r.Timeout), time.Duration(ww))
		}
		if len(r.Upstreams) == 0 {
			add("routes[%d].upstreams: at least one upstream is required", i)
		}
		for j, raw := range r.Upstreams {
			u, err := url.Parse(raw)
			switch {
			case err != nil:
				add("routes[%d].upstreams[%d]: %v", i, j, err)
			case u.Scheme != "http" && u.Scheme != "https":
				add("routes[%d].upstreams[%d]: %q must use http or https", i, j, raw)
			case u.Host == "":
				add("routes[%d].upstreams[%d]: %q has no host", i, j, raw)
			}
		}
	}
	return errors.Join(errs...)
}
