package config

import (
	"errors"
	"strconv"

	"gopkg.in/yaml.v3"
)

const (
	defaultSessionAffinityTTL      = "336h"
	defaultSessionAffinityRebindOn = "quota"
	sessionAffinityDefaultsVersion = 1
)

func needsSessionAffinityMigration(cfg *Config, optional bool) bool {
	return cfg.Routing.SessionAffinityDefaultsVersion < sessionAffinityDefaultsVersion && !cfg.Home.Enabled && (!optional || cfg.Port != 0)
}

// PreviewSessionAffinityMigration returns the routing settings after a normal
// server startup migrates an unmarked local configuration. It does not write
// the configuration or change its in-memory settings.
func (cfg *Config) PreviewSessionAffinityMigration() (RoutingConfig, bool) {
	if !needsSessionAffinityMigration(cfg, false) {
		return cfg.Routing, false
	}
	routing := cfg.Routing
	routing.applySessionAffinityDefaults()
	return routing, true
}

func (routing *RoutingConfig) applySessionAffinityDefaults() {
	routing.SessionAffinity = true
	routing.SessionAffinityTTL = defaultSessionAffinityTTL
	routing.SessionAffinityRebindOn = defaultSessionAffinityRebindOn
	routing.SessionAffinityDefaultsVersion = sessionAffinityDefaultsVersion
}

// Change only the first document, detaching aliases before mutating their
// targets. Validate all four settings before allowing a single atomic write.
func migrateSessionAffinity(data []byte, parsed *startupConfig) ([]byte, *startupConfig, error) {
	doc := deepCopyNode(parsed.docs[0])
	ProjectSessionAffinityDefaults(doc.Content[0])
	updated, err := encodeConfigDocument(doc, data, parsed.docs)
	if err != nil {
		return nil, nil, err
	}
	checked, err := validateStartupConfig(updated, false)
	if err != nil {
		return nil, nil, err
	}
	r := checked.cfg.Routing
	if len(checked.docs) != len(parsed.docs) || !r.SessionAffinity || r.SessionAffinityTTL != defaultSessionAffinityTTL || r.SessionAffinityRebindOn != defaultSessionAffinityRebindOn || r.SessionAffinityDefaultsVersion != sessionAffinityDefaultsVersion {
		return nil, nil, errors.New("could not verify session affinity migration")
	}
	return updated, checked, nil
}

// ProjectSessionAffinityDefaults overlays the effective server defaults on a
// private configuration view. It never modifies the file or the raw download.
func ProjectSessionAffinityDefaults(root *yaml.Node) {
	set := func(key, value, tag string) {
		path := []string{"routing", key}
		setConfigScalar(root, path, value)
		if tag != "!!str" {
			scalar := effectiveConfigValue(root, path...)
			scalar.Tag, scalar.Style = tag, 0
		}
	}
	set("session-affinity", "true", "!!bool")
	set("session-affinity-ttl", defaultSessionAffinityTTL, "!!str")
	set("session-affinity-rebind-on", defaultSessionAffinityRebindOn, "!!str")
	set("session-affinity-defaults-version", strconv.Itoa(sessionAffinityDefaultsVersion), "!!int")
}

// RetainReadOnlyAffinity keeps a read-only server's effective routing settings
// during unrelated file reloads until the operator supplies a marked config.
func (cfg *Config) RetainReadOnlyAffinity(previous *Config) {
	if cfg == nil || previous == nil || !previous.SessionAffinityInMemory || !needsSessionAffinityMigration(cfg, false) {
		return
	}
	cfg.SessionAffinityInMemory = true
	cfg.Routing.applySessionAffinityDefaults()
}
