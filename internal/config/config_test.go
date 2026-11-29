// same configuration in TOML and YAML must decode to identical structs.
// It catches tag typos and parsing differences.
package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestTOMLAndYAMLAreEquivalent(t *testing.T) {
	a, err := Load("../../configs/gateway.example.toml")
	if err != nil {
		t.Fatal(err)
	}
	b, err := Load("../../configs/gateway.example.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("toml and yaml differ:\n%+v\n%+v", a, b)
	}
	if a.Server.ReadHeaderTimeout.Std() != 5*time.Second {
		t.Fatalf("duration not parsed: %v", a.Server.ReadHeaderTimeout)
	}
}

func TestDefaultsApplyWhenKeysMissing(t *testing.T) {
	cfg, err := Load(write(t, "a.toml", "[server]\nport = 9000\n"))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Port != 9000 || cfg.Server.IdleTimeout.Std() != 120*time.Second || cfg.Log.Level != "info" {
		t.Fatalf("defaults lost: %+v", cfg)
	}
}

func TestUnknownKeysRejected(t *testing.T) {
	for name, body := range map[string]string{
		"a.toml": "[server]\nprot = 1\n",
		"a.yaml": "server:\n  prot: 1\n",
	} {
		if _, err := Load(write(t, name, body)); err == nil {
			t.Errorf("%s: typo in key was accepted", name)
		}
	}
}

func TestValidationReportsAllProblems(t *testing.T) {
	body := `
[server]
port = 70000
[log]
level = "loud"
[[routes]]
path = "orders"
upstreams = ["ftp://x"]
`
	_, err := Load(write(t, "bad.toml", body))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"server.port", "log.level", "routes[0].path", "must use http or https"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q:\n%v", want, err)
		}
	}
}

func TestProxyValidation(t *testing.T) {
	body := `
[server]
write_timeout = "10s"
[proxy]
max_idle_conns_per_host = 0
upstream_timeout = "20s"
[[routes]]
path = "/a"
upstreams = ["http://x:1"]
timeout = "60s"
`
	_, err := Load(write(t, "p.toml", body))
	if err == nil {
		t.Fatal("expected error")
	}
	for _, want := range []string{"max_idle_conns_per_host", "proxy.upstream_timeout", "routes[0].timeout"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q:\n%v", want, err)
		}
	}
}
