package config

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestSessionAffinityDefaultsUpgradeOnce(t *testing.T) {
	const tail = "---\r\n# keep this document\r\nx: false\r\n"
	const legacy = "port: 8317\nrouting:\n  strategy: fill-first\n  session-affinity: false # pinned comment\n  session-affinity-ttl: 1h\n  session-affinity-rebind-on: never\n  session-affinity-subagents: false\n  session-affinity-rebind-on-models: [custom]\n" + tail
	path := filepath.Join(t.TempDir(), "config.yaml")
	write := func(data []byte) {
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	read := func() []byte {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	write([]byte(legacy))
	old, err := LoadConfig(path)
	if err != nil || old.Routing.SessionAffinity || old.Routing.SessionAffinityRebindOn != "never" || old.Routing.SessionAffinityDefaultsVersion != 0 {
		t.Fatal("ordinary read changed explicit settings", err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadServerConfigOptional(path, false)
	if err != nil {
		t.Fatal(err)
	}
	r := cfg.Routing
	if !r.SessionAffinity || r.SessionAffinityTTL != "336h" || r.SessionAffinityRebindOn != "quota" || r.SessionAffinityDefaultsVersion != 1 || r.Strategy != "fill-first" || r.SessionAffinitySubagents == nil || *r.SessionAffinitySubagents || len(r.SessionAffinityRebindOnModels) != 1 || r.SessionAffinityRebindOnModels[0] != "custom" {
		t.Fatalf("unexpected routing: %+v", r)
	}
	saved := read()
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) || cfg.ServerID != old.ServerID || cfg.SourceHash != ComputeSourceHash(saved) || !bytes.HasSuffix(saved, []byte(tail)) || !bytes.Contains(saved, []byte("# pinned comment")) {
		t.Fatal("upgrade lost file metadata, comment or trailing document")
	}
	edited := bytes.ReplaceAll(saved, []byte("session-affinity: true"), []byte("session-affinity: false"))
	edited = bytes.ReplaceAll(edited, []byte("336h"), []byte("2h"))
	edited = bytes.ReplaceAll(edited, []byte("quota"), []byte("any"))
	write(edited)
	next, err := LoadServerConfigOptional(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if next.Routing.SessionAffinity || next.Routing.SessionAffinityTTL != "2h" || next.Routing.SessionAffinityRebindOn != "any" || !bytes.Equal(read(), edited) {
		t.Fatal("restart overwrote manual changes")
	}
}

func TestSessionAffinityDefaultsForMissingAndAliasedRouting(t *testing.T) {
	for _, raw := range []string{"port: 8317\n", "routing: null\n", "routing: {session-affinity-rebind-on: ' ', session-affinity-ttl: ''}\n"} {
		cfg, err := ParseConfigBytes([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		if !cfg.Routing.SessionAffinity || cfg.Routing.SessionAffinityTTL != "336h" || cfg.Routing.SessionAffinityRebindOn != "quota" {
			t.Fatalf("missing defaults: %+v", cfg.Routing)
		}
	}
	raw := []byte("port: 8317\nbase: &settings {strategy: round-robin, session-affinity: false, session-affinity-rebind-on: never}\nrouting: *settings\nother: *settings\n")
	data, err := PrepareServerConfigBytesForUploadWithOptional(raw, false)
	if err != nil {
		t.Fatal(err)
	}
	if !IsPreparedConfigFromSeed(raw, data) || IsPreparedConfigFromSeed(raw, bytes.ReplaceAll(data, []byte("336h"), []byte("2h"))) {
		t.Fatal("seed comparison failed")
	}
	cfg, err := ParsePreparedConfigBytes(data)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.Routing.SessionAffinity || cfg.Routing.Strategy != "round-robin" || cfg.Routing.SessionAffinityRebindOn != "quota" {
		t.Fatal("aliased routing not migrated")
	}
	doc, err := DecodeFirstConfigDocument(data)
	if err != nil {
		t.Fatal(err)
	}
	if effectiveConfigValue(doc.Content[0], "other", "session-affinity").Value != "false" {
		t.Fatal("shared alias was changed")
	}
	for _, input := range []string{"", "invalid: ["} {
		out, err := PrepareServerConfigBytesForUploadWithOptional([]byte(input), true)
		if err != nil || out != nil {
			t.Fatal("standby was rewritten", err)
		}
	}
}

func TestSessionAffinityDefaultsLegacySave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("port: 8317\n"), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.RequestRetry = 2
	if err = SaveConfigPreserveComments(path, cfg); err != nil {
		t.Fatal(err)
	}
	if raw, errRead := os.ReadFile(path); errRead != nil || bytes.Contains(raw, []byte("routing:")) {
		t.Fatal("legacy save inserted routing defaults", errRead)
	}
	cfg.Routing.SessionAffinity = false
	if err = SaveConfigPreserveComments(path, cfg); err != nil {
		t.Fatal(err)
	}
	if loaded, errLoad := LoadConfig(path); errLoad != nil || loaded.Routing.SessionAffinity {
		t.Fatal("legacy save lost explicit opt-out", errLoad)
	}
}
