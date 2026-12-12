package executor

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/MoeForge/moego/ojson"
	"github.com/gorilla/websocket"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/config"
	auth "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/auth"
	core "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/executor"
	usage "github.com/router-for-me/CLIProxyAPI/v8/sdk/cliproxy/usage"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/translator"
)

// A and B are independent creates. B finishes first. Continuing both branches
// must use the update associated with the parent ID, even when A finishes last.
func TestCodexDuplexEffortOutOfOrderCompletion(t *testing.T) {
	turns := []struct {
		id, parent, update string
		completed          []string
	}{
		{"a", "", "high", nil},
		{"b", "", "low", []string{"b", "a"}},
		{"child-a", "a", "", []string{"child-a"}},
		{"child-b", "b", "", []string{"child-b"}},
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer func() { _ = conn.Close() }()
		_ = conn.SetReadDeadline(time.Now().Add(8 * time.Second))
		emit := func(kind, id string) error {
			frame := fmt.Sprintf(`{"type":%q,"response":{"id":%q,"output":[],"usage":{"input_tokens":1,"output_tokens":1,"total_tokens":2}}}`, kind, id)
			return conn.WriteMessage(websocket.TextMessage, []byte(frame))
		}
		for _, turn := range turns {
			_, body, errRead := conn.ReadMessage()
			if errRead != nil {
				t.Error(errRead)
				return
			}
			if ojson.GetBytes(body, "type").String() != "response.create" ||
				ojson.GetBytes(body, "previous_response_id").String() != turn.parent ||
				ojson.GetBytes(body, "input.0.reasoning.effort").String() != turn.update ||
				ojson.GetBytes(body, "reasoning.effort").String() != "medium" {
				t.Errorf("%s unexpected upstream request: %s", turn.id, body)
				return
			}
			if errWrite := emit("response.created", turn.id); errWrite != nil {
				t.Error(errWrite)
				return
			}
			for _, id := range turn.completed {
				if errWrite := emit("response.completed", id); errWrite != nil {
					t.Error(errWrite)
					return
				}
			}
		}
		_, _, _ = conn.ReadMessage()
	}))
	defer server.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	input := make(chan core.WebsocketInput, 1)
	ctx = usage.WithRequestedModelAlias(core.WithWebsocketInput(core.WithDownstreamWebsocket(ctx), input), t.Name())
	capture := &codexResponseModelUsageCapture{alias: t.Name(), records: make(chan usage.Record, 8)}
	usage.RegisterNamedPlugin(t.Name(), capture)
	t.Cleanup(func() { usage.RegisterNamedPlugin(t.Name(), codexResponseModelNoopUsagePlugin{}) })
	exec := NewCodexWebsocketsExecutor(&config.Config{Codex: config.CodexConfig{ResponseSteering: true}})
	exec.store = &codexWebsocketSessionStore{}
	defer exec.CloseExecutionSession(t.Name())
	credential := &auth.Auth{ID: t.Name(), Provider: "codex", ProxyURL: "direct", Attributes: map[string]string{"api_key": "synthetic", "base_url": server.URL, "websockets": "true"}}
	opts := core.Options{SourceFormat: translator.FromString("codex"), Metadata: map[string]any{core.ExecutionSessionMetadataKey: t.Name()}}
	var result *core.StreamResult
	expect := func(kind, id string) {
		t.Helper()
		chunk, ok := <-result.Chunks
		if !ok || chunk.Err != nil || ojson.GetBytes(chunk.Payload, "type").String() != kind || ojson.GetBytes(chunk.Payload, "response.id").String() != id {
			t.Fatalf("want %s for %s, got %s, err=%v", kind, id, chunk.Payload, chunk.Err)
		}
	}
	want := map[string]string{"a": "high", "b": "low", "child-a": "high", "child-b": "low"}
	for _, turn := range turns {
		var parent, update string
		if turn.parent != "" {
			parent = fmt.Sprintf(`"previous_response_id":%q,`, turn.parent)
		}
		if turn.update != "" {
			update = fmt.Sprintf(`{"type":"configuration_update","reasoning":{"effort":%q}},`, turn.update)
		}
		body := []byte(fmt.Sprintf(`{"type":"response.create","model":"gpt-6-astra",%s"reasoning":{"effort":"medium"},"input":[%s{"role":"user","content":%q}]}`, parent, update, turn.id))
		if result == nil {
			var err error
			result, err = exec.ExecuteStream(ctx, credential, core.Request{Model: "gpt-6-astra", Payload: body}, opts)
			if err != nil {
				t.Fatal(err)
			}
		} else {
			input <- core.WebsocketInput{Payload: body}
		}
		expect("response.created", turn.id)
		for _, id := range turn.completed {
			expect("response.completed", id)
			if got := capture.await(t); got.Failed || got.ReasoningEffort != want[id] {
				t.Errorf("%s: failed=%v effort=%q, want success with %q", id, got.Failed, got.ReasoningEffort, want[id])
			}
		}
	}
	cancel()
	for range result.Chunks {
	}
}
