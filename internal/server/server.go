// package server  owns the HTTP listener lifecycle: start, serve, drain
package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"vgateway/internal/config"
)

// Run serves h until ctx is cancelled, then drains in-flight requests for at
// most cfg.ShutdownTimeout. If ready is non-nil it receives the bound address
// (useful for port 0 in tests).
func Run(ctx context.Context, cfg config.ServerConfig, h http.Handler, log *slog.Logger, ready chan<- net.Addr) error {
	ln, err := net.Listen("tcp", cfg.Addr())
	if err != nil {
		return err
	}

	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout.Std(),
		ReadTimeout:       cfg.ReadTimeout.Std(),
		WriteTimeout:      cfg.WriteTimeout.Std(),
		IdleTimeout:       cfg.IdleTimeout.Std(),
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}

	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()
	log.Info("listening", "addr", ln.Addr().String())
	if ready != nil {
		ready <- ln.Addr()
	}

	select {
	case err := <-serveErr: // listener died on its own
		return err
	case <-ctx.Done():
	}

	log.Info("shutting down", "timeout", cfg.ShutdownTimeout.Std().String())

	shutCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout.Std())
	defer cancel()

	if err := srv.Shutdown(shutCtx); err != nil {
		_ = srv.Close() // drain timed out: cut the remaining connections
		return err
	}
	if err := <-serveErr; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	log.Info("shutdown complete")
	return nil
}
