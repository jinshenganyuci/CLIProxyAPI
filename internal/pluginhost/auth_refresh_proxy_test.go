package pluginhost

import (
	"context"
	"os"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	sdkauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/auth"
	coreauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestPluginRefreshProxyMetadata(t *testing.T) {
	const oldProxy = "http://credential.test:8080"
	const newProxy = "http://changed.test:8080"
	const defaultProxy = "http://default.test:8080"
	for _, tc := range []struct {
		name      string
		proxy     string
		metadata  map[string]any
		wantProxy string
	}{
		{name: "partial metadata", metadata: map[string]any{"access_token": "refreshed"}, wantProxy: oldProxy},
		{name: "explicit metadata edit", metadata: map[string]any{"access_token": "refreshed", "proxy_url": newProxy}, wantProxy: newProxy},
		{name: "legacy metadata edit", metadata: map[string]any{"access_token": "refreshed", "proxy-url": newProxy}, wantProxy: newProxy},
		{name: "explicit proxy field edit", proxy: newProxy, metadata: map[string]any{"access_token": "refreshed"}, wantProxy: newProxy},
		{name: "explicit empty metadata", metadata: map[string]any{"access_token": "refreshed", "proxy_url": ""}},
		{name: "explicit null metadata", metadata: map[string]any{"access_token": "refreshed", "proxy_url": nil}},
	} {
		for _, path := range []string{"executor", "host"} {
			t.Run(tc.name+"/"+path, func(t *testing.T) {
				record := normalizeTestCapabilityRecord(capabilityRecord{id: "vendor-plugin", plugin: pluginapi.Plugin{Capabilities: pluginapi.Capabilities{
					AuthProvider: fakeAuthProvider{
						identifier: "vendor",
						refreshAuth: func(context.Context, pluginapi.AuthRefreshRequest) (pluginapi.AuthRefreshResponse, error) {
							return pluginapi.AuthRefreshResponse{Auth: pluginapi.AuthData{ProxyURL: tc.proxy, Metadata: tc.metadata}}, nil
						},
					},
				}}})
				host := newHostWithRecords(record)
				base := host.AuthDataToCoreAuth(pluginapi.AuthData{
					ID: "vendor-1", Provider: "vendor", ProxyURL: oldProxy,
					Metadata:    map[string]any{"access_token": "original", "proxy_url": oldProxy},
					StorageJSON: []byte(`{"type":"vendor","access_token":"original","proxy_url":"` + oldProxy + `"}`),
				}, "", "vendor.json")
				var next *coreauth.Auth
				var errRefresh error
				if path == "executor" {
					adapter := newExecutorAdapterForRecordForTest(host, record, &fakeExecutor{}, nil, nil)
					next, errRefresh = adapter.Refresh(t.Context(), base)
				} else {
					var handled bool
					next, handled, errRefresh = host.RefreshAuth(t.Context(), base)
					if !handled {
						t.Fatal("host did not handle plugin refresh")
					}
				}
				if errRefresh != nil || next == nil {
					t.Fatalf("plugin refresh: auth=%v error=%v", next, errRefresh)
				}
				merged := coreauth.MergeRefreshedAuth(base, base, next)
				if merged.ProxyURL != tc.wantProxy {
					t.Fatalf("merged proxy = %q, want %q", merged.ProxyURL, tc.wantProxy)
				}
				wantRoute := tc.wantProxy
				if wantRoute == "" {
					wantRoute = defaultProxy
				}
				cfg := &config.Config{SDKConfig: config.SDKConfig{ProxyURL: defaultProxy}}
				if gotRoute, errRoute := helps.ResolveExecutionProxy(t.Context(), cfg, merged); errRoute != nil || gotRoute != wantRoute {
					t.Errorf("runtime route = %q, err=%v, want %q", gotRoute, errRoute, wantRoute)
				}
				store := sdkauth.NewFileTokenStore()
				store.SetBaseDir(t.TempDir())
				saved, errSave := store.Save(t.Context(), merged)
				if errSave != nil {
					t.Fatal(errSave)
				}
				raw, errRead := os.ReadFile(saved)
				if errRead != nil {
					t.Fatal(errRead)
				}
				stored := ojson.ParseBytes(raw)
				proxy := stored.Get("proxy_url")
				if proxy.String() != tc.wantProxy || (tc.wantProxy == "" && proxy.Exists()) {
					t.Errorf("persisted proxy = %q, present=%v, want %q", proxy.String(), proxy.Exists(), tc.wantProxy)
				}
				if stored.Get("access_token").String() != "refreshed" {
					t.Error("refreshed token missing from persisted storage")
				}
			})
		}
	}
}
