package responses

import (
	"context"
	"errors"
	"testing"

	translatorcommon "github.com/router-for-me/CLIProxyAPI/v8/internal/translator/common"
)

func TestVertexParallelArgumentsIncompleteAtEOF(t *testing.T) {
	var param any
	frames := []string{
		`{"name":"reply","id":"a","willContinue":true}`,
		`{"name":"reply","id":"b","willContinue":true}`,
		`{"id":"b","partialArgs":[{"jsonPath":"$.text","stringValue":"B","willContinue":true}],"willContinue":true}`,
		`{"partialArgs":[{"jsonPath":"$.text","stringValue":"A"}]}`,
	}
	var finished []string
	for _, fc := range frames {
		line := `data: {"candidates":[{"content":{"parts":[{"functionCall":` + fc + `}]}}]}`
		for _, chunk := range ConvertGeminiResponseToOpenAIResponses(context.Background(), "gemini-3.1-pro-preview", nil, nil, []byte(line), &param) {
			switch event, data := parseSSEEvent(t, chunk); event {
			case "response.completed":
				t.Fatal("completed with an unfinished parallel call")
			case "response.output_item.done":
				finished = append(finished, data.Get("item.call_id").String())
			}
		}
	}
	if len(finished) != 1 || finished[0] != "a" {
		t.Fatalf("finished calls = %v, want only a", finished)
	}
	state := param.(*geminiToResponsesState)
	state.FinalizeToolInput()
	if !errors.Is(state.ToolInputError(), translatorcommon.ErrVertexPartialArgsIncomplete) {
		t.Fatalf("unexpected error on truncated arguments: %v", state.ToolInputError())
	}
}
