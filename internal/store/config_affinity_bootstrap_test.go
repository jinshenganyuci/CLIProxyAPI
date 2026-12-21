package store

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-git/go-git/v6"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

const affinityLegacyRouting = "routing:\n  strategy: fill-first\n  session-affinity: false\n  session-affinity-ttl: 1h\n  session-affinity-rebind-on: any\n"
const affinityOperatorRouting = "routing:\n  strategy: fill-first\n  session-affinity-defaults-version: 1\n  session-affinity: false\n  session-affinity-ttl: 5h\n  session-affinity-rebind-on: never\n"
const affinityBootstrapTail = "---\r\n# Preserve the trailing document.\r\nkeep: true\r\n"

func assertAffinityBootstrapMigration(t *testing.T, loaded *config.Config, data []byte) {
	t.Helper()
	if routing := loaded.Routing; routing.Strategy != "fill-first" || !routing.SessionAffinity || routing.SessionAffinityTTL != "336h" || routing.SessionAffinityRebindOn != "quota" {
		t.Fatalf("startup config routing = %+v", routing)
	}
	if loaded.SourceHash != config.ComputeSourceHash(data) || !bytes.Contains(data, []byte("session-affinity-defaults-version: 1")) || !bytes.HasSuffix(data, []byte(affinityBootstrapTail)) {
		t.Fatal("startup config did not preserve the committed snapshot, marker and trailing document")
	}
}

func TestGitAffinityBootstrapAdoptsWinningMigratedSeed(t *testing.T) {
	remote, first, second := gitWorkspacePair(t)
	const seed = "port: 8317\n" + affinityLegacyRouting + affinityBootstrapTail
	for _, replica := range []*GitTokenStore{first, second} {
		writeSeedTestFile(t, replica.ConfigPath(), seed)
	}
	var winner *config.Config
	first.pushFn = func(ctx context.Context, repo *git.Repository, opts *git.PushOptions) error {
		if winner != nil {
			t.Fatal("losing replica tried to publish a second migration")
		}
		var errBootstrap error
		winner, errBootstrap = second.BootstrapServerConfig(ctx, "")
		if errBootstrap != nil {
			t.Fatal(errBootstrap)
		}
		return repo.PushContext(ctx, opts)
	}
	loaded, errBootstrap := first.BootstrapServerConfig(t.Context(), "")
	if errBootstrap != nil {
		t.Fatal(errBootstrap)
	}
	data := readSeedTestFile(t, first.ConfigPath())
	assertAffinityBootstrapMigration(t, loaded, data)
	if winner == nil || loaded.ServerID == "" || loaded.ServerID != winner.ServerID || loaded.SourceHash != winner.SourceHash || !bytes.Equal(data, readSeedTestFile(t, second.ConfigPath())) {
		t.Fatal("Git replicas did not adopt the same migrated config")
	}
	assertRemoteFileContents(t, remote, "master", gitConfigPath, string(data))
}

func TestObjectAffinityBootstrapKeepsCASWinnerAndOrdinarySave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	const original = mirrorTestInitial + affinityLegacyRouting + affinityBootstrapTail
	const winner = mirrorTestInitial + affinityOperatorRouting + affinityBootstrapTail
	const ordinarySave = "port: 8329\n" + mirrorTestServer + affinityLegacyRouting + affinityBootstrapTail
	writeSeedTestFile(t, path, original)
	var gets, puts atomic.Int32
	store := objectConfigTestStore(t, path, func(w http.ResponseWriter, r *http.Request) {
		if strings.TrimSuffix(r.URL.Path, "/") == "/bucket" {
			switch r.Method {
			case http.MethodHead:
				w.WriteHeader(http.StatusOK)
			case http.MethodGet:
				w.Header().Set("Content-Type", "application/xml")
				_, _ = io.WriteString(w, "<ListBucketResult><Name>bucket</Name><IsTruncated>false</IsTruncated></ListBucketResult>")
			default:
				t.Errorf("unexpected bucket method %s", r.Method)
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		}
		if r.URL.Path != "/bucket/"+objectStoreConfigKey {
			t.Errorf("unexpected object path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if gets.Add(1) == 1 {
				respondObjectConfig(t, w, "\"original\"", original)
			} else {
				respondObjectConfig(t, w, "\"winner\"", winner)
			}
		case http.MethodPut:
			body, errRead := io.ReadAll(r.Body)
			if errRead != nil {
				t.Error(errRead)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch puts.Add(1) {
			case 1:
				if r.Header.Get("If-Match") != "\"original\"" || !bytes.Contains(body, []byte("session-affinity-defaults-version: 1")) || !bytes.Contains(body, []byte("session-affinity: true")) || !bytes.HasSuffix(body, []byte(affinityBootstrapTail)) {
					t.Errorf("unexpected first migration candidate: %q", body)
				}
				if local, errLocal := config.ReadConfigFile(path); errLocal != nil || string(local) != original {
					t.Errorf("uncommitted migration changed the local mirror: %v", errLocal)
				}
				w.WriteHeader(http.StatusPreconditionFailed)
			case 2:
				if r.Header.Get("If-Match") != "\"winner\"" || string(body) != ordinarySave {
					t.Errorf("ordinary save did not upload the exact edit against the winning baseline: %q", body)
				}
				w.Header().Set("ETag", "\"saved\"")
			default:
				t.Error("unexpected object config write")
				w.WriteHeader(http.StatusBadRequest)
			}
		default:
			t.Errorf("unexpected object method %s", r.Method)
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
	store.authDir = filepath.Join(t.TempDir(), "auths")
	loaded, errBootstrap := store.BootstrapServerConfig(t.Context(), "")
	if errBootstrap != nil {
		t.Fatal(errBootstrap)
	}
	if routing := loaded.Routing; routing.SessionAffinity || routing.SessionAffinityTTL != "5h" || routing.SessionAffinityRebindOn != "never" {
		t.Fatalf("startup replaced the winning operator values: %+v", routing)
	}
	if loaded.SourceHash != config.ComputeSourceHash([]byte(winner)) || string(readSeedTestFile(t, path)) != winner {
		t.Fatal("object store mirror did not use the exact winning bytes")
	}
	writeSeedTestFile(t, path, ordinarySave)
	if errPersist := store.PersistConfig(t.Context()); errPersist != nil {
		t.Fatal(errPersist)
	}
	if gets.Load() != 2 || puts.Load() != 2 || string(readSeedTestFile(t, path)) != ordinarySave {
		t.Fatal("ordinary object store save did not preserve the edit")
	}
}

func TestPostgresAffinityBootstrapMigratesUnmarkedTemplate(t *testing.T) {
	ctx := t.Context()
	db := startIntegrationPostgres(t)
	first := integrationPostgresConfigStore(db, t.TempDir())
	second := integrationPostgresConfigStore(db, t.TempDir())
	example := filepath.Join(t.TempDir(), "config.example.yaml")
	writeSeedTestFile(t, example, mirrorTestInitial+affinityLegacyRouting+affinityBootstrapTail)
	loaded, errBootstrap := first.BootstrapServerConfig(ctx, example)
	if errBootstrap != nil {
		t.Fatal(errBootstrap)
	}
	version, errRead := first.readConfigVersion(ctx)
	if errRead != nil || version == nil || !bytes.Equal(version.data, readSeedTestFile(t, first.ConfigPath())) {
		t.Fatalf("could not verify migrated PostgreSQL snapshot: %v", errRead)
	}
	assertAffinityBootstrapMigration(t, loaded, version.data)

	const edited = mirrorTestInitial + affinityOperatorRouting + affinityBootstrapTail
	writeSeedTestFile(t, first.ConfigPath(), edited)
	if errPersist := first.PersistConfig(ctx); errPersist != nil {
		t.Fatal(errPersist)
	}
	restarted, errRestart := second.BootstrapServerConfig(ctx, example)
	if errRestart != nil {
		t.Fatal(errRestart)
	}
	if restarted.SourceHash != config.ComputeSourceHash([]byte(edited)) || string(readSeedTestFile(t, second.ConfigPath())) != edited {
		t.Fatal("PostgreSQL startup did not preserve the edited routing values")
	}
}
