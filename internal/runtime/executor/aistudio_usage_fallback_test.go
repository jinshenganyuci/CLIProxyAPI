package executor

import (
	"io"
	"net/http"
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/runtime/executor/helps"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/wsrelay"
	cliproxyauth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	cliproxyexecutor "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	sdktranslator "github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

func TestAIStudioStreamUsageFallbackRespectsRelayEndAndAlt(t *testing.T) {
	const content = `data: {"candidates":[{"content":{"role":"model","parts":[{"text":"OK"}]},"index":0}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":1,"totalTokenCount":4}}` + "\n\n"
	const finish = `data: {"candidates":[{"index":0,"finishReason":"STOP"}]}` + "\n\n"
	for _, tc := range []struct {
		name      string
		alt       string
		relayErr  error
		wantUsage int
	}{
		{name: "clean_sse", wantUsage: 1},
		{name: "non_sse", alt: "json"},
		{name: "broken_relay", relayErr: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			exec := NewAIStudioExecutor(&config.Config{}, "aistudio", nil)
			req := cliproxyexecutor.Request{
				Model:   "gemini-2.5-pro",
				Payload: []byte(`{"contents":[{"role":"user","parts":[{"text":"hi"}]}]}`),
			}
			opts := cliproxyexecutor.Options{Stream: true, SourceFormat: sdktranslator.FormatGemini, Alt: tc.alt}
			body := translatedPayload{toFormat: sdktranslator.FormatGemini, payload: req.Payload}
			reporter := helps.NewUsageReporter(t.Context(), "aistudio", req.Model, &cliproxyauth.Auth{ID: t.Name(), Provider: "aistudio"})

			first := wsrelay.StreamEvent{Type: wsrelay.MessageTypeStreamStart, Status: http.StatusOK}
			events := make(chan wsrelay.StreamEvent, 2)
			events <- wsrelay.StreamEvent{Type: wsrelay.MessageTypeStreamChunk, Payload: []byte(content + finish)}
			events <- wsrelay.StreamEvent{Type: wsrelay.MessageTypeStreamEnd, Err: tc.relayErr}
			close(events)

			var gotUsage int
			var sawFiltered, sawFinish, sawError bool
			for chunk := range exec.consumeStream(t.Context(), nil, req, opts, body, req.Payload, reporter, nil, first, events) {
				if chunk.Err != nil {
					sawError = true
					continue
				}
				if ojson.GetBytes(chunk.Payload, "cpaUsageMetadata.totalTokenCount").Int() == 4 {
					sawFiltered = true
				}
				if ojson.GetBytes(chunk.Payload, "candidates.0.finishReason").String() == "STOP" {
					sawFinish = true
				}
				if ojson.GetBytes(chunk.Payload, "usageMetadata").Exists() {
					gotUsage++
					if !sawFinish || ojson.GetBytes(chunk.Payload, "usageMetadata.totalTokenCount").Int() != 4 {
						t.Errorf("unexpected usage frame: %s", chunk.Payload)
					}
				}
			}
			if !sawFiltered || !sawFinish || sawError != (tc.relayErr != nil) || gotUsage != tc.wantUsage {
				t.Fatalf("filtered=%v finish=%v error=%v usage frames=%d, want %d", sawFiltered, sawFinish, sawError, gotUsage, tc.wantUsage)
			}
		})
	}
}
