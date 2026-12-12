package executor

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestGeminiInBandErrorSettlesUsageWithPendingFilter(t *testing.T) {
	const pending = `data: {"candidates":[{"content":{"parts":[{"text":"` + filterNotice856 + `"}]}}]}` + "\n\n"
	const errFrame = `data: [{"response":{"error":{"code":503,"message":"unavailable"},` + "\n" +
		`data: "usageMetadata":{"promptTokenCount":12,"candidatesTokenCount":8,"totalTokenCount":20}}}]` + "\n\n"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if issue6258TokenResponse(w, r) {
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, pending+errFrame)
	}))
	defer server.Close()

	for _, provider := range []string{"gemini", "vertex_api_key", "vertex_service_account"} {
		t.Run(provider, func(t *testing.T) {
			ctx, exec, auth := issue6258Executor(t, provider, server.URL)
			capture := &providerV810UsageCapture{authID: auth.ID, records: make(chan usage.Record, 8)}
			usage.RegisterNamedPlugin(auth.ID, capture)
			t.Cleanup(func() { usage.RegisterNamedPlugin(auth.ID, antigravityUsageNoop{}) })
			failures := 0
			for chunk := range issue6258StartStream(t, ctx, exec, auth, `{"input":"hello","stream":true}`) {
				if len(chunk.Payload) != 0 {
					t.Errorf("unexpected payload before failed termination: %s", chunk.Payload)
				}
				if chunk.Err != nil {
					failures++
					var status cliproxyexecutor.StatusError
					if !errors.As(chunk.Err, &status) || status.StatusCode() != http.StatusServiceUnavailable {
						t.Errorf("error = %v, want 503", chunk.Err)
					}
				}
			}
			records := providerV810UsageRecords(t, capture)
			if failures != 1 || len(records) != 1 || !records[0].Failed || records[0].Fail.StatusCode != http.StatusServiceUnavailable ||
				records[0].Detail.InputTokens != 12 || records[0].Detail.OutputTokens != 8 || records[0].Detail.TotalTokens != 20 {
				t.Fatalf("failures=%d usage=%+v, want one 503 with 12/8/20 tokens", failures, records)
			}
		})
	}
}

func TestVertexCountTokensPreservesImageEditMaskAndFinalRules(t *testing.T) {
	const model = "gemini-nano-banana-3"
	req := cliproxyexecutor.Request{Model: model, Payload: []byte(`{
		"model":"gemini-nano-banana-3",
		"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"Edit"},{"type":"input_image","image_url":"data:image/png;base64,QkFTRQ=="}]}],
		"tools":[{"type":"image_generation","input_image_mask":{"image_url":"data:image/png;base64,TUFTSw=="}}],
		"tool_choice":{"type":"image_generation"}
	}`)}
	cfg := &config.Config{}
	cfg.DisableImageGeneration = config.DisableImageGenerationChat
	cfg.Payload.Override = []config.PayloadRule{{
		Models: []config.PayloadModelRule{{Name: "*"}},
		Params: map[string]any{"audit.calls.-1": "count"},
	}}
	for _, provider := range []string{"vertex_api_key", "vertex_service_account"} {
		for _, path := range []string{"/v1/images/edits", "/v1/responses"} {
			t.Run(provider+path, func(t *testing.T) {
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					if issue6258TokenResponse(w, r) {
						return
					}
					body, errRead := io.ReadAll(r.Body)
					if errRead != nil || ojson.GetBytes(body, "audit.calls.#").Int() != 1 {
						t.Errorf("expected one final override, body=%s err=%v", body, errRead)
					}
					mask := ojson.GetBytes(body, "contents.0.parts.2.imageMetadata.referenceType").String()
					if (mask == "MASK") != (path == "/v1/images/edits") {
						t.Errorf("unexpected mask for %s: %s", path, body)
					}
					w.Header().Set("Content-Type", "application/json")
					_, _ = io.WriteString(w, `{"totalTokens":42}`)
				}))
				defer server.Close()
				ctx, _, auth := issue6258Executor(t, provider, server.URL)
				opts := cliproxyexecutor.Options{
					SourceFormat:    sdktranslator.FormatOpenAIResponse,
					OriginalRequest: req.Payload,
					Metadata:        map[string]any{cliproxyexecutor.RequestPathMetadataKey: path},
				}
				if _, errCount := NewGeminiVertexExecutor(cfg).CountTokens(ctx, auth, req, opts); errCount != nil {
					t.Fatal(errCount)
				}
			})
		}
	}
}
