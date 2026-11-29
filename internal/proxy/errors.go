package proxy

import (
	"context"
	"errors"
	"net"
	"net/http"
)

// 499 is nginx's convention for "client closed the request". It is never seen
// by the client (they are gone); it exists so logs and metrics can tell client
// aborts apart from real upstream failures.
const statusClientClosed = 499

// classify turns a proxy error into the status the gateway answers with.
func classify(err error) (status int, code string) {
	var tooBig *http.MaxBytesError
	var netErr net.Error
	switch {
	case errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge, "payload_too_large"
	case errors.Is(err, context.Canceled):
		return statusClientClosed, "client_closed_request"
	case errors.Is(err, context.DeadlineExceeded):
		return http.StatusGatewayTimeout, "gateway_timeout"
	case errors.As(err, &netErr) && netErr.Timeout():
		return http.StatusGatewayTimeout, "gateway_timeout"
	default:
		return http.StatusBadGateway, "bad_gateway"
	}
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_, _ = w.Write([]byte(`{"error":"` + code + `"}` + "\n"))
}
