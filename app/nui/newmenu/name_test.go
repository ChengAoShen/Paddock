package newmenu

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// names records what the Hub is asked to call an agent.
type names struct {
	*sample.Mock
	task client.NewTask
	add  client.AddAgentInput
}

func (n *names) CreateTask(ctx context.Context, t client.NewTask) (*client.Task, error) {
	n.task = t
	return n.Mock.CreateTask(ctx, t)
}

func (n *names) AddAgent(ctx context.Context, id string, in client.AddAgentInput) (string, error) {
	n.add = in
	return n.Mock.AddAgent(ctx, id, in)
}

const nameBox = "Name (optional)"

func open(t *testing.T, at nui.NewAt) (*nui.App, *names, *ui.Tester) {
	t.Helper()
	n := &names{Mock: sample.New(false)}
	a, _ := nuitest.App(t, n, "en", "/settings")
	tt := nuitest.Window(t, a.View, 1440, 1000)
	a.OpenNew(at)
	nuitest.Settle(tt)
	nuitest.Want(t, tt, nameBox)
	return a, n, tt
}

// The name typed is the agent's, in the sidebar and wherever it shows; with
// none it is what the Hub gives.
func TestNameGiven(t *testing.T) {
	a, n, tt := open(t, nui.NewAt{Prompt: "apply for the award"})
	nuitest.Click(t, tt, nameBox)
	tt.Type("  Travel Award ")
	nuitest.Click(t, tt, "Start")
	if len(n.task.Members) != 1 || n.task.Members[0].Name != "Travel Award" {
		t.Fatalf("asked for %+v", n.task.Members)
	}
	a.Refresh()
	nuitest.Settle(tt)
	nuitest.Want(t, tt, "Travel Award")

	_, n, tt = open(t, nui.NewAt{Prompt: "apply for the award"})
	nuitest.Click(t, tt, "Start")
	if len(n.task.Members) != 1 || n.task.Members[0].Name != "" {
		t.Fatalf("no name typed, asked for %+v", n.task.Members)
	}
}

func TestNameUnderAnAgent(t *testing.T) {
	_, n, tt := open(t, nui.NewAt{Parent: "a-backend", Prompt: "write tests"})
	nuitest.Click(t, tt, nameBox)
	tt.Type("Payments")
	nuitest.Click(t, tt, "Start")
	if n.add.Name != "Payments" || n.add.Task != "write tests" {
		t.Fatalf("asked for %+v", n.add)
	}
}

// A template's lead has the name saved with it, unless another is typed.
func TestNameOverATemplate(t *testing.T) {
	a, _ := nuitest.App(t, sample.New(false), "en", "/settings")
	id := SaveTemplate(a, "Pair", []TemplateAgent{{Member: client.Member{Program: "claude"}, Name: "Boss"}, {Member: client.Member{Program: "claude"}, Name: "Hands"}}, nil)
	for typed, want := range map[string]string{"": "Boss", "Chief": "Chief"} {
		l, err := plan(a, a.Workspace(), DefaultProject(a.Workspace()), client.Member{Program: "claude", Name: typed}, "do it", more{tpl: id})
		if err != nil {
			t.Fatal(err)
		}
		if m := l.task.Members; len(m) != 2 || m[0].Name != want || m[1].Name != "Hands" {
			t.Errorf("typed %q: %+v", typed, m)
		}
	}
}
