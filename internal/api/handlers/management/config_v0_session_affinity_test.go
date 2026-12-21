package management

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestConfigV0YAMLPutPreservesSessionAffinityMigration(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const endpoint = "/v0/management/config.yaml"
	const marker = "session-affinity-defaults-version"
	const stableServer = "server:\n  server-id: aaaaaaaa-1111-4444-8888-bbbbbbbbbbbb\n"
	const suffix = "---\r\n# preserve this document\r\nother: true\r\n"
	const previous = "port: 8317\nrouting: {session-affinity: true, " + marker + ": 2}\n"
	const edit = "routing: {session-affinity: false, session-affinity-ttl: 8h, session-affinity-rebind-on: never"
	for _, tc := range []struct {
		name, previous, edit string
		wantVersion          int
		wantExact            bool
	}{
		{name: "omitted marker", previous: previous, edit: edit + "}\n", wantVersion: 2},
		{name: "lower marker", previous: previous, edit: edit + ", " + marker + ": 1}\n", wantVersion: 2},
		{name: "unchanged marker", previous: previous, edit: edit + ", " + marker + ": 2}\n", wantVersion: 2, wantExact: true},
		{name: "advanced marker", previous: previous, edit: edit + ", " + marker + ": 3}\n", wantVersion: 3, wantExact: true},
		{name: "unmarked old config", previous: "port: 8317\n", edit: edit + "}\n", wantExact: true},
		{name: "repair malformed suffix", previous: previous + "---\nbroken: [\n", edit: edit + "}\n", wantVersion: 2},
		{name: "aliased routing", previous: previous, edit: strings.Replace(edit, "routing: {", "routing-template: &route {", 1) + "}\nrouting: *route\n", wantVersion: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(stableServer+tc.previous), 0o600); err != nil {
				t.Fatal(err)
			}
			h := &Handler{configFilePath: path}
			router := gin.New()
			router.PUT(endpoint, h.PutConfigYAML)
			const note = "# keep the operator comment\n"
			body := note + stableServer + "port: 8317\n" + tc.edit + suffix
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodPut, endpoint, strings.NewReader(body)))
			if response.Code != http.StatusOK {
				t.Fatalf("status %d; body %s", response.Code, response.Body.String())
			}
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantExact && string(data) != body {
				t.Fatalf("rewrote the submitted bytes without changing the marker:\n%s", data)
			}
			if !bytes.Contains(data, []byte(note)) || !bytes.HasSuffix(data, []byte(suffix)) {
				t.Fatalf("lost the operator comment or trailing document:\n%s", data)
			}
			if tc.name == "aliased routing" {
				doc, errDecode := config.DecodeFirstConfigDocument(data)
				if errDecode != nil {
					t.Fatal(errDecode)
				}
				merge := configV8Node(doc.Content[0], []string{"routing", "<<"})
				if merge == nil || merge.Alias == nil || merge.Value != "route" {
					t.Fatalf("lost the submitted routing alias:\n%s", data)
				}
			}
			var loaded *config.Config
			if tc.wantVersion > 0 {
				loaded, err = config.LoadServerConfigOptional(path, false)
			} else {
				loaded, err = config.LoadConfig(path)
			}
			if err != nil {
				t.Fatal(err)
			}
			routing := loaded.Routing
			if routing.SessionAffinity || routing.SessionAffinityTTL != "8h" || routing.SessionAffinityRebindOn != "never" || routing.SessionAffinityDefaultsVersion != tc.wantVersion {
				t.Fatalf("did not preserve the operator settings after reload: %+v", routing)
			}
		})
	}
}
