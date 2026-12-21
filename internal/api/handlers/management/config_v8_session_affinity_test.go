package management

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"gopkg.in/yaml.v3"
)

func TestConfigV8PreservesSessionAffinityDefaultsVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const marker = "session-affinity-defaults-version"
	const base = "/v8/management/config"
	for _, tc := range []struct {
		name, method, endpoint, body string
		unmarked                     bool
		wantVersion, wantAffinity    string
	}{
		{name: "JSON replacement", method: http.MethodPut, endpoint: base, body: `{"routing":{"session-affinity":false}}`, wantVersion: "2", wantAffinity: "false"},
		{name: "YAML replacement without routing", method: http.MethodPut, endpoint: base + ".yaml", body: "server: {port: 8320}\n", wantVersion: "2"},
		{name: "YAML replacement with lower version", method: http.MethodPut, endpoint: base + ".yaml", body: "routing: {session-affinity: false, " + marker + ": 1}\n", wantVersion: "2", wantAffinity: "false"},
		{name: "routing replacement", method: http.MethodPut, endpoint: base + "/routing", body: `{"session-affinity":false}`, wantVersion: "2", wantAffinity: "false"},
		{name: "routing null patch", method: http.MethodPatch, endpoint: base, body: `{"routing":null}`, wantVersion: "2"},
		{name: "marker null patch", method: http.MethodPatch, endpoint: base, body: `{"routing":{"session-affinity-defaults-version":null}}`, wantVersion: "2", wantAffinity: "true"},
		{name: "higher marker version", method: http.MethodPut, endpoint: base + "/routing/" + marker, body: `3`, wantVersion: "3", wantAffinity: "true"},
		{name: "marker deletion", method: http.MethodDelete, endpoint: base + "/routing/" + marker, wantVersion: "2", wantAffinity: "true"},
		{name: "routing deletion", method: http.MethodDelete, endpoint: base + "/routing", wantVersion: "2"},
		{name: "unmarked configuration", method: http.MethodPatch, endpoint: base, body: `{"routing":{"session-affinity":false}}`, unmarked: true, wantAffinity: "false"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "config.yaml")
			raw := "config-version: 8\nserver: {port: 8317}\nrouting:\n  session-affinity: true\n"
			if !tc.unmarked {
				raw += "  " + marker + ": 2\n"
			}
			if errWrite := os.WriteFile(file, []byte(raw), 0600); errWrite != nil {
				t.Fatal(errWrite)
			}
			cfg, errParse := config.ParseConfigBytes([]byte(raw))
			if errParse != nil {
				t.Fatal(errParse)
			}
			h := &Handler{cfg: cfg, configFilePath: file}
			router := gin.New()
			router.Handle(tc.method, base, h.ConfigV8)
			router.Handle(tc.method, base+".yaml", h.ConfigV8)
			router.Handle(tc.method, base+"/*path", h.ConfigV8)
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(tc.method, tc.endpoint, strings.NewReader(tc.body)))
			if response.Code != http.StatusOK {
				t.Fatalf("status=%d body=%s", response.Code, response.Body.String())
			}
			saved, errRead := os.ReadFile(file)
			if errRead != nil {
				t.Fatal(errRead)
			}
			doc, errDecode := config.DecodeFirstConfigDocument(saved)
			if errDecode != nil {
				t.Fatal(errDecode)
			}
			assertField := func(field, tag, want string) {
				t.Helper()
				node := configV8Node(doc.Content[0], []string{"routing", field})
				if want == "" && node == nil {
					return
				}
				if node == nil || node.Kind != yaml.ScalarNode || node.ShortTag() != tag || node.Value != want {
					t.Fatalf("routing.%s: want %q, saved config is:\n%s", field, want, saved)
				}
			}
			assertField(marker, "!!int", tc.wantVersion)
			assertField("session-affinity", "!!bool", tc.wantAffinity)
		})
	}
}
