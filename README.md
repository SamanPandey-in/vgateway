# vgateway

### Layout:
```
vgateway/
  cmd/vgateway/main.go            entrypoint: flags, config, logger, signals
  cmd/mockupstream/main.go        mock backends for benchmarks
  cmd/loadgen/main.go             load generator
  internal/config/config.go       types, defaults, validation
  internal/config/load.go file    loading, strict parsing
  internal/config/config_test.go 
  internal/server/server.go       listener lifecycle
  internal/server/server_test.go  listener lifecycle
  configs/gateway.example.toml
  configs/gateway.example.yaml
```

### Target request pipeline:

```text
Client
  -> Server (timeouts, connection limits)
  -> Recover (panic to 500, never crash)
  -> RequestID/Trace (x-request-id, traceparent, span)
  -> AccessLog
  -> BodyLimit (counts real bytes)
  -> HeaderPolicy (strip spoofable headers, client IP)
  -> Router (longest prefix match -> route)
  -> Auth (JWT, per route)
  -> RateLimit (per user/tier, local + Redis leases)
  -> LoadBalancer (strategy, health, circuit breaker, retry)
  -> Proxy (pooled transport, streaming)
  -> Upstream
```
