package thinking_test

import (
	"testing"

	"github.com/MoeForge/moego/ojson"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/registry"
	"github.com/router-for-me/CLIProxyAPI/v8/internal/thinking"
	_ "github.com/router-for-me/CLIProxyAPI/v8/internal/thinking/provider/codex"
)

// The effective effort is identical, but only native timeline updates can be
// inherited by subsequent WebSocket requests. Use the real catalog flags here.
func TestCodexCatalogEffortUpdateUsage(t *testing.T) {
	const input = `{"reasoning":{"effort":"medium"},"input":[{"role":"user","content":"hi"},{"type":"configuration_update","reasoning":{"effort":"max"}}]}`
	for _, tc := range []struct {
		model, baseline string
		inheritable     bool
	}{
		{"gpt-6.3-astra", "medium", true},
		{"gpt-6-chat-thinking", "max", false},
	} {
		t.Run(tc.model, func(t *testing.T) {
			info := registry.LookupStaticModelInfoByChannel(tc.model, "codex")
			if info == nil {
				t.Fatalf("missing Codex model %s", tc.model)
			}
			doc := ojson.NewDocString(input)
			if err := thinking.ApplyThinkingWithModelInfoDoc(doc, []byte(input), tc.model, "openai-response", "codex", "codex", info); err != nil {
				t.Fatal(err)
			}
			if got := doc.Get("reasoning.effort").String(); got != tc.baseline {
				t.Fatalf("baseline = %q, want %q", got, tc.baseline)
			}
			if got := thinking.ExtractCodexReasoningEffortDoc(doc); got != "max" {
				t.Fatalf("effective document effort = %q, want max", got)
			}
			effort, updated := thinking.ExtractCodexUsageEffort(doc.Bytes())
			if effort != "max" || updated != tc.inheritable {
				t.Fatalf("WebSocket usage effort = (%q, %t), want (max, %t)", effort, updated, tc.inheritable)
			}
		})
	}
}
