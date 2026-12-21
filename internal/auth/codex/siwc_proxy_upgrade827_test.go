package codex

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	baseauth "github.com/router-for-me/CLIProxyAPI/v8/internal/auth"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
)

func TestUpgrade827SIWCRefreshKeepsProxyAndDeviceIsolation(t *testing.T) {
	for _, tc := range []struct{ name, proxyA, proxyB, deviceA, deviceB string }{
		{"different_proxy", "http://proxy-a.invalid:8080", "http://proxy-b.invalid:8080", "device-a", "device-a"},
		{"different_device", "direct", "direct", "device-a", "device-b"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			journal := &memoryRefreshJournal{}
			started := make(chan struct{}, 2)
			release := make(chan struct{})
			var once sync.Once
			var workers sync.WaitGroup
			t.Cleanup(func() { once.Do(func() { close(release) }); workers.Wait() })
			type result struct {
				data           *CodexSIWCTokenData
				err            error
				access, device string
			}
			results := make(chan result, 2)
			for i, proxy := range []string{tc.proxyA, tc.proxyB} {
				auth := NewCodexAuthWithProxyURL(nil, proxy)
				auth.SetRefreshJournal(journal)
				access, device := []string{"access-a", "access-b"}[i], []string{tc.deviceA, tc.deviceB}[i]
				auth.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
					started <- struct{}{}
					<-release
					return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Request: req, Body: io.NopCloser(strings.NewReader(`{"access_token":"` + access + `","refresh_token":"rotated","scope":"chatgpt.tokens.use.direct","expires_in":3600}`))}, nil
				})
				workers.Add(1)
				go func() {
					defer workers.Done()
					// Distinct grants may refresh independently; the journal forbids
					// submitting one grant twice, regardless of its route or device.
					data, err := auth.RefreshSIWCTokens(t.Context(), t.Name()+"/"+access, "same-client", device)
					results <- result{data, err, access, device}
				}()
			}
			deadline := time.NewTimer(2 * time.Second)
			defer deadline.Stop()
			for range 2 {
				select {
				case <-started:
				case <-deadline.C:
					t.Fatal("SIWC refresh incorrectly shared a result across a proxy or device boundary")
				}
			}
			once.Do(func() { close(release) })
			for range 2 {
				got := <-results
				if got.err != nil || got.data == nil || got.data.AccessToken != got.access || got.data.DeviceID != got.device {
					t.Fatalf("SIWC refresh used another route/device: error=%v", got.err)
				}
			}
		})
	}
}

func TestSIWCForcedRefreshCannotJoinPendingGrantAcrossRoutesOrDevices(t *testing.T) {
	for _, test := range []struct {
		name, proxy, device string
	}{
		{name: "different_proxy", proxy: "http://proxy-b.invalid:8080", device: "device-a"},
		{name: "different_device", proxy: "http://proxy-a.invalid:8080", device: "device-b"},
	} {
		t.Run(test.name, func(t *testing.T) {
			journal := &memoryRefreshJournal{}
			owner := NewCodexAuthWithProxyURL(nil, "http://proxy-a.invalid:8080")
			other := NewCodexAuthWithProxyURL(nil, test.proxy)
			owner.SetRefreshJournal(journal)
			other.SetRefreshJournal(journal)

			started := make(chan struct{})
			release := make(chan struct{})
			releaseOwner := sync.OnceFunc(func() { close(release) })
			var workers sync.WaitGroup
			t.Cleanup(func() { releaseOwner(); workers.Wait() })
			owner.httpClient.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
				close(started)
				<-release
				return &http.Response{
					StatusCode: http.StatusOK,
					Header:     make(http.Header),
					Request:    req,
					Body:       io.NopCloser(strings.NewReader(`{"access_token":"access-a","refresh_token":"rotated","scope":"chatgpt.tokens.use.direct","expires_in":3600}`)),
				}, nil
			})
			var otherCalls atomic.Int32
			other.httpClient.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
				otherCalls.Add(1)
				return nil, errors.New("unexpected second refresh request")
			})
			type result struct {
				data *CodexSIWCTokenData
				err  error
			}
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			ctx = baseauth.WithSkipRefreshReadiness(ctx)
			refresh := func(auth *CodexAuth, device string) <-chan result {
				done := make(chan result, 1)
				workers.Add(1)
				go func() {
					defer workers.Done()
					data, err := auth.RefreshSIWCTokens(ctx, t.Name(), "same-client", device)
					done <- result{data, err}
				}()
				return done
			}
			first := refresh(owner, "device-a")
			select {
			case <-started:
			case got := <-first:
				t.Fatalf("owner returned before transport: %v", got.err)
			case <-ctx.Done():
				t.Fatal("owner did not reach the transport")
			}
			select {
			case got := <-refresh(other, test.device):
				if got.data != nil || !IsRefreshOutcomeUnknown(got.err) || otherCalls.Load() != 0 {
					t.Fatalf("pending refresh grant crossed route or device: error=%v second egress calls=%d", got.err, otherCalls.Load())
				}
			case <-ctx.Done():
				t.Fatal("different route or device joined the pending refresh")
			}
			releaseOwner()
			got := <-first
			if got.err != nil || got.data == nil || got.data.DeviceID != "device-a" {
				t.Fatalf("owner refresh failed or returned the wrong device: %v", got.err)
			}
		})
	}
}

func TestUpgrade827SIWCInvalidProxyFailsClosed(t *testing.T) {
	auth := NewCodexAuthWithProxyURL(nil, "invalid://synthetic-proxy")
	auth.SetRefreshJournal(&memoryRefreshJournal{})
	_, err := auth.RefreshSIWCTokens(context.Background(), t.Name(), "synthetic-client", "synthetic-device")
	var preSend *RefreshPreSendError
	if !errors.As(err, &preSend) || preSend.Stage != "proxy-config" || preSend.Cause == nil || !strings.Contains(preSend.Cause.Error(), "proxy") || IsRefreshOutcomeUnknown(err) {
		t.Fatalf("invalid proxy did not fail closed before send: %v", err)
	}
}

func TestUpgrade827SIWCSelectedProxyAndExplicitDirectUseOnlyTheirRoute(t *testing.T) {
	var direct, selected, global atomic.Int32
	respond := func(w http.ResponseWriter) {
		_, _ = io.WriteString(w, `{"access_token":"synthetic-access","refresh_token":"synthetic-refresh","scope":"chatgpt.tokens.use.direct","expires_in":3600}`)
	}
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { direct.Add(1); respond(w) }))
	defer origin.Close()
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { selected.Add(1); respond(w) }))
	defer proxy.Close()
	canary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { global.Add(1); w.WriteHeader(http.StatusBadGateway) }))
	defer canary.Close()
	previous := siwcTokenEndpointURL
	siwcTokenEndpointURL = origin.URL
	defer func() { siwcTokenEndpointURL = previous }()
	cfg := &config.Config{AuthDir: t.TempDir()}
	cfg.ProxyURL = canary.URL
	for i, route := range []string{proxy.URL, "direct"} {
		data, err := NewCodexAuthWithProxyURL(cfg, route).RefreshSIWCTokens(t.Context(), t.Name()+"/"+strconv.Itoa(i), "synthetic-client", "synthetic-device")
		if err != nil || data.AccessToken != "synthetic-access" {
			t.Fatalf("route %d: %v", i, err)
		}
		if selected.Load() != 1 || direct.Load() != int32(i) || global.Load() != 0 {
			t.Fatalf("unexpected egress: selected=%d direct=%d global=%d", selected.Load(), direct.Load(), global.Load())
		}
	}
}
