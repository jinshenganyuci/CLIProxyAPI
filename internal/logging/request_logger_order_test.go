package logging

import (
	"strings"
	"testing"
	"time"
)

func TestLogHeaderOrderingPreservesValuesAndRedaction(t *testing.T) {
	input := NonStreamingLogInput{
		Method:           "POST",
		URL:              "/v1/responses",
		RequestTimestamp: time.Unix(1, 0).UTC(),
		RequestHeaders: map[string][]string{
			"X-Z":           {"last"},
			"Authorization": {"Bearer synthetic-client-token"},
			"X-A":           {"second", "first"},
		},
		StatusCode: 400,
		ResponseHeaders: map[string][]string{
			"X-S": {"end"},
			"X-R": {"two", "one"},
		},
	}
	logger := &FileRequestLogger{}
	var output strings.Builder
	if err := logger.writeNonStreamingLogInput(&output, input, "", nil, nil); err != nil {
		t.Fatal(err)
	}
	data := output.String()
	for _, want := range []string{
		"=== HEADERS ===\nAuthorization: ",
		"\nX-A: second\nX-A: first\nX-Z: last\n",
		"\nHeaders:\nX-R: two\nX-R: one\nX-S: end\n",
	} {
		if !strings.Contains(data, want) {
			t.Errorf("log missing ordered header sequence %q", want)
		}
	}
	if strings.Contains(data, "synthetic-client-token") || input.RequestHeaders["Authorization"][0] != "Bearer synthetic-client-token" {
		t.Fatal("header redaction leaked a value or mutated the input")
	}
}
