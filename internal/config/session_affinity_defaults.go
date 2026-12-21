package config

import (
	"errors"
	"strconv"
)

const (
	defaultSessionAffinityTTL      = "336h"
	defaultSessionAffinityRebindOn = "quota"
	sessionAffinityDefaultsVersion = 1
)

func needsSessionAffinityMigration(cfg *Config, optional bool) bool {
	return cfg.Routing.SessionAffinityDefaultsVersion < sessionAffinityDefaultsVersion && !cfg.Home.Enabled && (!optional || cfg.Port != 0)
}

// Change only the first document, detaching aliases before mutating their
// targets. Validate all four settings before allowing a single atomic write.
func migrateSessionAffinity(data []byte, parsed *startupConfig) ([]byte, *startupConfig, error) {
	doc := deepCopyNode(parsed.docs[0])
	root := doc.Content[0]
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
