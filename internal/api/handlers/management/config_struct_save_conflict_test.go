package management

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
	"github.com/gin-gonic/gin"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestStructConfigSaveRejectsInterveningFileEdit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("port: 8317\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	load := func() *config.Config {
		t.Helper()
		cfg, err := config.LoadConfig(path)
		if err != nil {
			t.Fatal(err)
		}
		return cfg
	}
	read := func() []byte {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	h := NewHandler(load(), path, nil)
	put := func(handle gin.HandlerFunc, body string, status int) {
		t.Helper()
		recorder := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(recorder)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(body))
		c.Request.Header.Set("Content-Type", "application/json")
		handle(c)
		if recorder.Code != status {
			t.Fatalf("save returned %d, want %d: %s", recorder.Code, status, recorder.Body.String())
		}
	}
	assertHash := func(data []byte) {
		t.Helper()
		if got, want := h.configSnapshot().SourceHash, config.ComputeSourceHash(data); got != want {
			t.Fatalf("management SourceHash = %q, want %q", got, want)
		}
	}

	put(h.PutRequestRetry, `{"value":3}`, http.StatusOK)
	assertHash(read())
	put(h.PutRequestRetry, `{"value":7}`, http.StatusOK)
	saved := read()
	assertHash(saved)

	manual := bytes.Replace(saved, []byte("port: 8317"), []byte("port: 8318 # manual edit"), 1)
	if bytes.Equal(manual, saved) {
		t.Fatal("expected existing port for the manual edit")
	}
	if err := os.WriteFile(path, manual, 0o600); err != nil {
		t.Fatal(err)
	}
	put(h.PutRequestLog, `{"value":true}`, http.StatusConflict)
	if !bytes.Equal(read(), manual) {
		t.Fatal("conflicting request overwrote the manual edit")
	}
	assertHash(saved)
	if h.configSnapshot().RequestLog {
		t.Fatal("rejected request changed the management snapshot")
	}

	h.SetConfig(load())
	put(h.PutRequestRetry, `{"value":9}`, http.StatusOK)
	assertHash(read())
	if disk := load(); disk.Port != 8318 || disk.RequestRetry != 9 || disk.RequestLog {
		t.Fatalf("unexpected final config: port=%d request-retry=%d request-log=%v", disk.Port, disk.RequestRetry, disk.RequestLog)
	}
}

func TestDeletePluginReportsFileDeletedOnConfigConflict(t *testing.T) {
	pluginsDir := writeManagementPluginFile(t, "sample")
	pluginPath, err := pluginFilePath(pluginsDir, "sample")
	if err != nil || pluginPath == "" {
		t.Fatalf("locate plugin: path=%q err=%v", pluginPath, err)
	}
	configPath := filepath.Join(t.TempDir(), "config.yaml")
	initial := fmt.Sprintf("plugins:\n  dir: %q\n  configs:\n    sample:\n      enabled: true\n", pluginsDir)
	if err = os.WriteFile(configPath, []byte(initial), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.LoadConfig(configPath)
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(cfg, configPath, nil)
	manual, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	manual = append(manual, "\n# editor change\n"...)
	if err = os.WriteFile(configPath, manual, 0o600); err != nil {
		t.Fatal(err)
	}

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Params = gin.Params{{Key: "id", Value: "sample"}}
	c.Request = httptest.NewRequest(http.MethodDelete, "/v0/management/plugins/sample", nil)
	h.DeletePlugin(c)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("delete returned %d, want 409: %s", recorder.Code, recorder.Body.String())
	}
	var response struct {
		Error       string `json:"error"`
		Path        string `json:"path"`
		FileDeleted bool   `json:"file_deleted"`
	}
	if err = json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.Error != "config_save_failed" || response.Path != pluginPath || !response.FileDeleted {
		t.Fatalf("unexpected partial deletion response: %s", recorder.Body.String())
	}
	if _, err = os.Stat(pluginPath); !os.IsNotExist(err) {
		t.Fatalf("plugin file stat error = %v, want not exist", err)
	}
	if current, errRead := os.ReadFile(configPath); errRead != nil || !bytes.Equal(current, manual) {
		t.Fatalf("disk config did not preserve the edit: %v", errRead)
	}
	if _, exists := h.configSnapshot().Plugins.Configs["sample"]; !exists {
		t.Fatal("plugin config was removed despite the conflict")
	}
}
