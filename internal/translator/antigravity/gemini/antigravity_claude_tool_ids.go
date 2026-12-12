package gemini

import (
	"github.com/MoeForge/moego/ojson"
	translatorcommon "github.com/router-for-me/CLIProxyAPI/v8/internal/translator/common"
)

// EnsureAntigravityClaudeFunctionCallIDsDoc fills missing Claude tool IDs in a wrapped request.
func EnsureAntigravityClaudeFunctionCallIDsDoc(modelName string, doc *ojson.Doc) bool {
	return translatorcommon.EnsureAntigravityClaudeFunctionCallIDsDocAt(modelName, doc, "request.")
}
