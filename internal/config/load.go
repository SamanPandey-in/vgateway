// now strictness depends on the library:
// BurntSushi returns the set of keys it did not map. (md.Undecoded())
// goccy takes a yaml.Strict() option. Both end in an error for unknown keys
package config

import (
	"bytes"
	"strings"
	"os"
	"fmt"
	"path/filepath"

	"github.com/BurntSushi/toml"
	"github.com/goccy/go-yaml"
)

// Load reads a .toml, .yaml, and .yml files on top of the Default(), rejects unknown
// keys (a typo must never silently disable a feature), then validates.
func Load(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, fmt.Errorf("read config: %w", err)
	}
	cfg := Default()

	switch strings.ToLower(filepath.Ext(path)) {
	case ".toml":
		md, err := toml.Decode(string(raw), &cfg)
		if err != nil {
			return Config{}, fmt.Errorf("parse %s: %w", path, err)
		}
		if un := md.Undecoded(); len(un) > 0 {
			return Config{}, fmt.Errorf("parse %s: unknown keys %v", path, un)
		}
	case ".yaml", ".yml":
		dec :=  yaml.NewDecoder(bytes.NewReader(raw), yaml.Strict())
		if err := dec.Decode(&cfg); err != nil {
			return Config{}, fmt.Errorf("parse %s: %w", path, err)
		}
	default:
		return Config{}, fmt.Errorf("unsupported config extension %q (use .toml, .yaml or .yml)", filepath.Ext(path))
	}

	if err := cfg.Validate(); err != nil {
		return Config{}, fmt.Errorf("invalid config %s:\n%w", path, err)
	}
	return cfg, nil
}
