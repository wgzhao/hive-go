package hiveconf

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// BeelineConfig holds connection defaults and named URL aliases loaded from
// beeline-hs2-connection.xml and beeline-site.xml.
type BeelineConfig struct {
	// Properties holds all beeline.hs2.connection.* properties (suffix lowercased
	// is not performed; keys are stored as in XML).
	Properties map[string]string
	// Aliases maps named connection aliases from beeline.hs2.jdbc.url.<name>
	// (excluding "default") to their JDBC/hive2 URL strings.
	Aliases map[string]string
	// DefaultURL is the resolved URL from beeline.hs2.jdbc.url.default, if any.
	DefaultURL string
}

// LoadBeeline loads beeline-site.xml and beeline-hs2-connection.xml from the
// standard search directories in increasing precedence order:
//  1. confDir (typically HIVE_CONF_DIR or $HIVE_HOME/conf)
//  2. $BEELINE_CONF_DIR
//  3. $HOME/.beeline
//
// Missing files are silently ignored; malformed XML returns an error.
func LoadBeeline(confDir string) (*BeelineConfig, error) {
	cfg := &BeelineConfig{
		Properties: map[string]string{},
		Aliases:    map[string]string{},
	}

	var dirs []string
	addDir := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		for _, existing := range dirs {
			if existing == d {
				return
			}
		}
		dirs = append(dirs, d)
	}

	addDir(confDir)
	addDir(os.Getenv("BEELINE_CONF_DIR"))
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		addDir(filepath.Join(home, ".beeline"))
	}

	const urlPrefix = "beeline.hs2.jdbc.url."
	var rawDefault string

	for _, dir := range dirs {
		for _, filename := range []string{"beeline-site.xml", "beeline-hs2-connection.xml"} {
			props, err := Load(filepath.Join(dir, filename))
			if err != nil {
				return nil, err
			}
			for k, v := range props {
				lowerK := strings.ToLower(k)
				if strings.HasPrefix(lowerK, urlPrefix) {
					name := strings.TrimSpace(k[len(urlPrefix):])
					if name == "" {
						continue
					}
					if strings.EqualFold(name, "default") {
						rawDefault = v
					} else {
						cfg.Aliases[name] = v
					}
					continue
				}
				if strings.HasPrefix(lowerK, "beeline.hs2.connection.") {
					cfg.Properties[lowerK] = v
				}
			}
		}
	}

	if rawDefault != "" {
		if resolved, ok := cfg.LookupAlias(rawDefault); ok {
			cfg.DefaultURL = resolved
		} else {
			cfg.DefaultURL = rawDefault
		}
	}

	return cfg, nil
}

// LookupAlias finds a named connection URL (case-insensitive fallback).
func (b *BeelineConfig) LookupAlias(name string) (string, bool) {
	if b == nil || name == "" {
		return "", false
	}
	if v, ok := b.Aliases[name]; ok {
		return v, true
	}
	for k, v := range b.Aliases {
		if strings.EqualFold(k, name) {
			return v, true
		}
	}
	return "", false
}

// AliasNames returns the sorted list of saved connection alias names.
func (b *BeelineConfig) AliasNames() []string {
	if b == nil || len(b.Aliases) == 0 {
		return nil
	}
	names := make([]string, 0, len(b.Aliases))
	for k := range b.Aliases {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
