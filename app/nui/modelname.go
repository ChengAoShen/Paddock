package nui

import "strings"

// programModelNames are names programs give their own models that are
// words, not model ids (Claude Code's "Default (recommended)"): shown in
// the page's language. Any other name shows as the program gives it.
var programModelNames = map[string]string{
	"Default (recommended)": "Default (recommended)",
	"Default":               "Default",
}

// ProgramModelName is a model's name as its program gives it, in the
// page's language when it is a word rather than an id.
func ProgramModelName(name string) string {
	if en, ok := programModelNames[name]; ok {
		return T(en)
	}
	// "Default (recommended) · <the model it runs on>"
	if head, tail, ok := strings.Cut(name, " · "); ok {
		if en, ok := programModelNames[head]; ok {
			return T(en) + " · " + tail
		}
	}
	return name
}
