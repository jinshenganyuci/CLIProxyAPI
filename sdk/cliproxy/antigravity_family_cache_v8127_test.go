package cliproxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/router-for-me/CLIProxyAPI/v8/sdk/config"
)

func TestV8127AntigravityBareFamilyProbeKeepsGroupLimits(t *testing.T) {
	resetAntigravityCapabilityCache()
	t.Cleanup(resetAntigravityCapabilityCache)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{
			"models":{
				"gemini-4-neon-high":{"model":"MODEL_M532","maxOutputTokens":0},
				"gemini-4-neon-low":{"model":"MODEL_M534","maxOutputTokens":65536},
				"gemini-4-neon-xhigh":{"model":"MODEL_M535","maxOutputTokens":65536}
			},
			"groupedModels":{"gemini-4-neon":{"supportedThinkingLevels":[{"thinkingSuffix":"low"},{"thinkingSuffix":"high"}]}}
		}`)
	}))
	t.Cleanup(srv.Close)
	svc := &Service{cfg: &config.Config{}}
	auth := antigravityTestAuth("bare-group-probe-8127", srv.URL)
	for _, stage := range []string{"fresh", "cached"} {
		hints := svc.fetchAntigravityModelCapabilityHintsForAuth(t.Context(), auth)
		levels := hints.thinkingGroups["gemini-4-neon"]
		if levels["low"] != 65536 {
			t.Fatalf("%s probe lost thinking group limits: %v", stage, levels)
		}
		models, candidates := svc.antigravityModelsAndCandidatesForHintsWithConfig(auth, hints, svc.cfg)
		for _, list := range [][]*ModelInfo{models, candidates} {
			index := slices.IndexFunc(list, func(m *ModelInfo) bool { return m != nil && m.ID == "gemini-4-neon" })
			if index < 0 || list[index].Thinking == nil || !slices.Equal(list[index].Thinking.Levels, []string{"low"}) {
				t.Fatalf("%s bare model must advertise only the eligible low level", stage)
			}
		}
		levels["low"] = 0
	}
}
