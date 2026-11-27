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
		return fmt.Errorf("invalid duration %q:%w", b, err)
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
	Log    LogConfig    `toml:"log" yaml:"log"`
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

type Route struct {
	Path      string   `toml:"path" yaml:"path"`
	Upstreams []string `toml:"upstreams" yaml:"upstreams"`
}

// Addr returns host:port for net.Listen
func (s *ServerConfig) Addr() string { return fmt.Sprintf("%s:%d", s.Host, s.Port) }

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
		"server:read_header_timeout": c.Server.ReadHeaderTimeout,
		"server:read_timeout":        c.Server.ReadTimeout,
		"server:write_timeout":       c.Server.WriteTimeout,
		"server:idle_timeout":        c.Server.IdleTimeout,
		"server:shutdown_timeout":    c.Server.ShutdownTimeout,
	} {
		if d < 0 {
			add("%s: cannot be negative", name)
		}
	}

	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		add("log.level: %q must be one of debug | info | warn | error", c.Log.Level)
	}
	switch c.Log.Format {
	case "json", "text":
	default:
		add("log.format: %q must be one of json | text", c.Log.Format)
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
		if len(r.Upstreams) == 0 {
			add("routes[%d].upstreams: atleast one upstream is required", i)
		}
		for j, raw := range r.Upstreams {
			u, err := url.Parse(raw)
			switch {
			case err != nil:
				add("routes[%d].upstreams[%d]: %v", i, j, err)
			case u.Scheme != "http" && u.Scheme != "https":
				add("routes[%d].upstreams[%d]: %q must use http or https", i, j, raw)
			case u.Host == "":
				add("routes[%d]:upstreams[%d]: %q has no host", i, j, raw)
			}
		}
	}
	return errors.Join(errs...)
}
