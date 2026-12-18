package routing

import (
	"testing"

	"paddock/app/client"
	"paddock/app/nui"
)

// Who asks: a team's role names are in the page's language; a model or
// a name of the person's own stays.
func TestNodeLabelRoles(t *testing.T) {
	nui.SetLang("zh")
	t.Cleanup(func() { nui.SetLang("en") })
	for in, want := range map[client.FlowNode]string{
		{Col: client.ColAsk, Label: "Reviewer"}: "审查者",
		{Col: client.ColAsk, Label: "lead"}:     "负责人",
		{Col: client.ColAsk, Label: "后端"}:       "后端",
		{Col: client.ColModel, Label: "lead"}:   "lead",
	} {
		if got := nodeLabel(in); got != want {
			t.Errorf("%+v: %q, want %q", in, got, want)
		}
	}
}
