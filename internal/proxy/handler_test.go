package proxy

import (
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"vgateway/internal/config"
)

type echo struct {
	Method string      `json:"method"`
	Path   string      `json:"path"`
	Query  string      `json:"query"`
	Host   string      `json:"host"`
	Header http.Header `json:"header"`
}

// echoServer replies with what it received, so tests can inspect the rewrite.
func echoServer(t *testing.T) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/slow":
			select {
			case <-time.After(2 * time.Second):
			case <-r.Context().Done():
			}
			return
		case "/hop":
			w.Header().Set("Connection", "X-Secret")
			w.Header().Set("X-Secret", "must-not-reach-client")
			w.Header().Set("Keep-Alive", "timeout=5")
		}
		_ = json.NewEncoder(w).Encode(echo{r.Method, r.URL.Path, r.URL.RawQuery, r.Host, r.Header})
	}))
	t.Cleanup(s.Close)
	return s
}

// gateway builds a gateway in front of the given routes and returns its URL.
func gateway(t *testing.T, mutate func(*config.Config), routes ...config.Route) string {
	t.Helper()
	cfg := config.Default()
	cfg.Routes = routes
	if mutate != nil {
		mutate(&cfg)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	h, err := New(cfg, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s.URL
}

func get[T any](t *testing.T, url string) (T, *http.Response) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var v T
	_ = json.NewDecoder(resp.Body).Decode(&v)
	return v, resp
}

func TestForwardsPathAndQuery(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/api", Upstreams: []string{up.URL}})
	e, resp := get[echo](t, gw+"/api/orders/42?x=1&y=2")
	if resp.StatusCode != 200 || e.Path != "/api/orders/42" || e.Query != "x=1&y=2" {
		t.Fatalf("got %d %+v", resp.StatusCode, e)
	}
}

func TestStripPrefix(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/api", Upstreams: []string{up.URL}, StripPrefix: true})
	for in, want := range map[string]string{"/api/orders": "/orders", "/api": "/", "/api/": "/"} {
		e, _ := get[echo](t, gw+in)
		if e.Path != want {
			t.Errorf("%s -> upstream saw %q, want %q", in, e.Path, want)
		}
	}
}

func TestUpstreamBasePathIsJoined(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/api", Upstreams: []string{up.URL + "/v1"}, StripPrefix: true})
	e, _ := get[echo](t, gw+"/api/orders")
	if e.Path != "/v1/orders" {
		t.Fatalf("path = %q", e.Path)
	}
}

func TestHostHeader(t *testing.T) {
	up := echoServer(t)
	upHost := strings.TrimPrefix(up.URL, "http://")
	gw := gateway(t, nil,
		config.Route{Path: "/a", Upstreams: []string{up.URL}},
		config.Route{Path: "/b", Upstreams: []string{up.URL}, PreserveHost: true})
	if e, _ := get[echo](t, gw+"/a"); e.Host != upHost {
		t.Errorf("default: upstream saw Host %q, want %q", e.Host, upHost)
	}
	if e, _ := get[echo](t, gw+"/b"); e.Host == upHost {
		t.Errorf("preserve_host: upstream saw its own host %q", e.Host)
	}
}

func TestNoRoute404(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/api", Upstreams: []string{up.URL}})
	_, resp := get[any](t, gw+"/nope")
	if resp.StatusCode != 404 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestClientCannotSpoofForwardedFor(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/", Upstreams: []string{up.URL}})
	req, _ := http.NewRequest("GET", gw+"/x", nil)
	req.Header.Set("X-Forwarded-For", "6.6.6.6")
	req.Header.Set("Forwarded", "for=6.6.6.6")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var e echo
	_ = json.NewDecoder(resp.Body).Decode(&e)
	if got := e.Header.Get("X-Forwarded-For"); got != "127.0.0.1" {
		t.Errorf("X-Forwarded-For = %q, want only the real client", got)
	}
	if e.Header.Get("Forwarded") != "" {
		t.Errorf("Forwarded header leaked through: %q", e.Header.Get("Forwarded"))
	}
}

func TestHopByHopHeadersRemoved(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/", Upstreams: []string{up.URL}})
	_, resp := get[echo](t, gw+"/hop")
	if resp.Header.Get("X-Secret") != "" || resp.Header.Get("Keep-Alive") != "" {
		t.Fatalf("hop-by-hop headers reached the client: %v", resp.Header)
	}
}

func TestPathTraversalCannotEscapeRoute(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/public", Upstreams: []string{up.URL}})
	// Raw request, because Go's client would clean the URL for us.
	conn, err := net.Dial("tcp", strings.TrimPrefix(gw, "http://"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = io.WriteString(conn, "GET /public/../admin HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	b, _ := io.ReadAll(conn)
	if !strings.Contains(string(b), "404") { // normalised to /admin, which has no route
		t.Fatalf("traversal was not blocked:\n%s", b)
	}
}

func TestEncodedSlashRejected(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/", Upstreams: []string{up.URL}})
	_, resp := get[any](t, gw+"/a%2Fb")
	if resp.StatusCode != 400 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestUpstreamDown502(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	dead := "http://" + l.Addr().String()
	l.Close() // nothing listens here any more
	gw := gateway(t, nil, config.Route{Path: "/", Upstreams: []string{dead}})
	_, resp := get[any](t, gw+"/x")
	if resp.StatusCode != 502 {
		t.Fatalf("status %d", resp.StatusCode)
	}
}

func TestSlowUpstream504(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/", Upstreams: []string{up.URL}, Timeout: config.Duration(100 * time.Millisecond)})
	start := time.Now()
	_, resp := get[any](t, gw+"/slow")
	if resp.StatusCode != 504 || time.Since(start) > time.Second {
		t.Fatalf("status %d after %v", resp.StatusCode, time.Since(start))
	}
}

func TestBodyLimit(t *testing.T) {
	up := echoServer(t)
	gw := gateway(t, func(c *config.Config) { c.Proxy.MaxRequestBodyBytes = 1024 },
		config.Route{Path: "/", Upstreams: []string{up.URL}})

	// Declared Content-Length too large: rejected up front.
	resp, _ := http.Post(gw+"/x", "text/plain", strings.NewReader(strings.Repeat("a", 4096)))
	if resp.StatusCode != 413 {
		t.Errorf("content-length case: status %d", resp.StatusCode)
	}
	// Chunked (unknown length): caught while streaming.
	req, _ := http.NewRequest("POST", gw+"/x", io.NopCloser(strings.NewReader(strings.Repeat("a", 4096))))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 413 {
		t.Errorf("chunked case: status %d", resp.StatusCode)
	}
	// Small body passes.
	resp, _ = http.Post(gw+"/x", "text/plain", strings.NewReader("ok"))
	if resp.StatusCode != 200 {
		t.Errorf("small body: status %d", resp.StatusCode)
	}
}

func TestRoundRobinAcrossUpstreams(t *testing.T) {
	a, b := echoServer(t), echoServer(t)
	gw := gateway(t, nil, config.Route{Path: "/", Upstreams: []string{a.URL, b.URL}})
	hosts := map[string]int{}
	for range 10 {
		e, _ := get[echo](t, gw+"/x")
		hosts[e.Host]++
	}
	if len(hosts) != 2 || hosts[strings.TrimPrefix(a.URL, "http://")] != 5 {
		t.Fatalf("distribution: %v", hosts)
	}
}
