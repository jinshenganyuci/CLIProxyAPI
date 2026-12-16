package responses

import (
	"bytes"
	"testing"

	"github.com/MoeForge/moego/ojson"
)

func TestCodexCommentaryWithRelayedToolImage(t *testing.T) {
	input := []byte(`{"input":[
		{"type":"reasoning","encrypted_content":"cpa:commentary:v1","summary":[{"type":"summary_text","text":"Checking the image."}]},
		{"type":"function_call","name":"view_image","call_id":"call_image","arguments":"{}"},
		{"type":"function_call_output","call_id":"call_image","output":[
			{"type":"input_text","text":"cpa:commentary:v1"},
			{"type":"input_image","image_url":"data:image/png;base64,AA=="}
		]},
		{"role":"user","content":"Describe it."}
	]}`)
	before := bytes.Clone(input)
	out, err := ConvertOpenAIResponsesRequestToOpenAIChatCompletions("test", input, true)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(input, before) {
		t.Fatal("translation modified the caller's request")
	}
	messages := ojson.GetBytesNoCopy(out, "messages").Array()
	if len(messages) != 3 || messages[0].Get("role").String() != "assistant" ||
		messages[0].Get("content.0.text").String() != "Checking the image." ||
		messages[0].Get("reasoning_content").Exists() || messages[0].Get("tool_calls.0.id").String() != "call_image" {
		t.Fatalf("commentary and tool call were not restored together: %s", out)
	}
	if messages[1].Get("role").String() != "tool" || messages[1].Get("tool_call_id").String() != "call_image" ||
		messages[1].Get("content").String() != "cpa:commentary:v1" {
		t.Fatalf("literal tool text changed: %s", out)
	}
	if messages[2].Get("role").String() != "user" || messages[2].Get("content.#").Int() != 3 ||
		messages[2].Get("content.0.text").String() != responsesToolResultImageRelayNotice ||
		messages[2].Get("content.1.image_url.url").String() != "data:image/png;base64,AA==" ||
		messages[2].Get("content.2.text").String() != "Describe it." {
		t.Fatalf("tool image was not relayed into the user message: %s", out)
	}
}
