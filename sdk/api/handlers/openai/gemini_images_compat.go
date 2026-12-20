package openai

import "github.com/gin-gonic/gin"

// streamGeminiImagesFromResponses preserves the pre-v8.1.32 internal test and
// extension hook while routing through the provider-aware Responses image path.
func (h *OpenAIAPIHandler) streamGeminiImagesFromResponses(c *gin.Context, responsesReq []byte, imageModel, responseFormat, streamPrefix string) {
	h.streamImagesFromResponses(c, responsesReq, responseFormat, streamPrefix)
}
