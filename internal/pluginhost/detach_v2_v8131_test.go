package pluginhost

import (
	"errors"
	"testing"

	wire "github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginabi/v2"
	"github.com/router-for-me/CLIProxyAPI/v8/sdk/pluginapi"
)

func TestV8131DetachAbortsReservedV2Stream(t *testing.T) {
	host := New()
	instance := &hostCallbackInstance{}
	ctx := withHostCallbackIdentity(t.Context(), "owner", instance)
	client := testBinaryClient{fn: func(frame *wire.Frame, _ func(*wire.Frame) error) error {
		var req rpcExecutorRequest
		if err := decodeV2(frame, &req); err != nil {
			t.Fatal(err)
		}
		host.streams.mu.Lock()
		stream := host.streams.streams[req.StreamID]
		host.streams.mu.Unlock()
		if stream == nil || stream.gate == nil || !callbackContextExists(host, req.HostCallbackID) {
			t.Fatal("missing reserved stream or callback context")
		}
		done := make(chan error, 1)
		go func() { done <- host.streams.awaitV2(ctx, req.StreamID, true) }()
		select {
		case <-stream.gate.waiting:
		case err := <-done:
			t.Fatalf("callback returned before detach: %v", err)
		}

		host.closeHostHTTPCallbackInstance("owner", instance)
		select {
		case <-stream.gate.ready:
		default:
			t.Fatal("detach left the callback waiting for activation")
		}
		if err := <-done; !errors.Is(err, errStreamBridgeClosed) {
			t.Fatalf("waiting callback returned %v", err)
		}
		if callbackContextExists(host, req.HostCallbackID) {
			t.Fatal("callback context survived detach")
		}
		return errStreamBridgeClosed
	}}
	adapter := &rpcPluginAdapter{id: "owner", host: host, instance: instance, client: client}
	if _, err := adapter.ExecuteStream(t.Context(), pluginapi.ExecutorRequest{}); !errors.Is(err, errStreamBridgeClosed) {
		t.Fatalf("ExecuteStream returned %v", err)
	}
}
