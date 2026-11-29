// THE ENTRYPOINT:
// signal.NotfiyContext turns SIGINT and SIGTERM into context cancellation. Everything downstream just watches ctx.
// flag.Visit iterates only flags the user actually passed. That is how "flags overrides file" works without confusing "not set" with "set to zero"..
// run() returns an error and main prints it and exists 1. This keeps defer working, since os.Exit skips deferred calls.

package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"vgateway/internal/config"
	"vgateway/internal/proxy"
	"vgateway/internal/server"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "gatewayd:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		cfgPath  = flag.String("config", envOr("GATEWAY_CONFIG", "configs/gateway.toml"), "path to .toml or .yaml config")
		port     = flag.Int("port", 0, "override server.port")
		logLevel = flag.String("log-level", "", "override log.level")
	)
	flag.Parse()

	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}

	// Precedence: defaults < file < flags. Only flags the user actually set win.
	flag.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "port":
			cfg.Server.Port = *port
		case "log-level":
			cfg.Log.Level = *logLevel
		}
	})
	if err := cfg.Validate(); err != nil {
		return err
	}

	log := newLogger(cfg.Log)
	slog.SetDefault(log)

	gw, err := proxy.New(cfg, log)
	if err != nil {
		return err
	}
	// The gateway dispatches by itself: ServeMux would redirect unclean paths
	// before our path sanitizing could see them.
	root := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status":"ok"}`))
			return
		}
		gw.ServeHTTP(w, r)
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return server.Run(ctx, cfg.Server, root, log, nil)
}

func newLogger(c config.LogConfig) *slog.Logger {
	var lvl slog.Level
	_ = lvl.UnmarshalText([]byte(c.Level))
	opts := &slog.HandlerOptions{Level: lvl}
	if c.Format == "text" {
		return slog.New(slog.NewTextHandler(os.Stderr, opts))
	}
	return slog.New(slog.NewJSONHandler(os.Stderr, opts))
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
