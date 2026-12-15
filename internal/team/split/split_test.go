package split

import (
	"context"
	"paddock/internal/team"
	"strings"
	"testing"

	"paddock/internal/acp/acptest"
	"paddock/internal/agentd"
)

// TestSplitFlow: a conversation is split (docs/archive/CONCEPTS-愿景-2026-11.md §5.1): suggest falls
// back to the heuristic when the model's answer is not JSON, preview
// returns context packs with secrets masked, split starts the lines with
// only their packs and records them, the parent keeps a split_out card,
// and rejoin brings a digest back.
func TestSplitFlow(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	id := meta.ID
	const secret = "sk-ant-api03-" + "AAAABBBBCCCCDDDDEEEEFFFFGGGGHHHHIIIIJJJJKKKKLLLL"
	e.m.Prompt(ctx, id, agentd.PromptRequest{Text: "Build the sign-in form and the passkey handlers. The staging key is " + secret + "\n" +
		acptest.Script(acptest.Step{Say: "Plan: the form in web/signin, the handlers in internal/auth."})})
	e.idle(t, id, 1)
	e.m.Prompt(ctx, id, turnScript(acptest.Step{Write: "notes.md", Content: "plan"}, acptest.Step{Say: "Wrote notes.md."}))
	e.idle(t, id, 2)
	hist, _ := e.h.Store().History(id)
	if len(hist) < 4 {
		t.Fatalf("history %d", len(hist))
	}

	// Suggest: the fake gateway's model answers prose, not JSON.
	var sg Suggestion
	e.post(t, "/v1/sessions/"+id+"/split/suggest", SuggestRequest{Max: 3, Lang: "en"}, &sg)
	if sg.Source != "heuristic" || sg.Error == "" || len(sg.Proposals) == 0 {
		t.Fatalf("suggest %+v", sg)
	}
	for _, p := range sg.Proposals {
		if p.Name == "" || p.Goal == "" {
			t.Fatalf("proposal without name or goal: %+v", p)
		}
	}

	// Preview two lines from the first exchange: packs carry the goal and
	// the excerpts, with the key masked.
	lines := []LineSpec{
		{Name: "Form", Goal: "Build the sign-in form", Messages: []string{hist[0].ID, hist[1].ID}, Agent: "fake2"},
		{Name: "Handlers", Goal: "Build the passkey handlers", Messages: []string{hist[0].ID}, Files: []string{"notes.md"}, Agent: "fake"},
	}
	var pv Preview
	e.post(t, "/v1/sessions/"+id+"/split/preview", SplitRequest{Lines: lines}, &pv)
	if len(pv.Packs) != 2 || pv.Packs[0].Goal != "Build the sign-in form" || len(pv.Packs[0].Excerpts) == 0 {
		t.Fatalf("preview %+v", pv)
	}
	for _, p := range pv.Packs {
		for _, x := range p.Excerpts {
			if strings.Contains(x.Text, secret) {
				t.Fatalf("secret in a pack: %q", x.Text)
			}
		}
	}
	if len(pv.Packs[0].Masked) == 0 {
		t.Errorf("masked not counted: %+v", pv.Packs[0])
	}

	// Split with the (edited) packs; the lines run on their own scripts.
	pv.Packs[0].Goal = "Build the sign-in form, light and dark"
	for i := range pv.Packs {
		pv.Packs[i].Prompt = acptest.Script(acptest.Step{Say: "line " + pv.Packs[i].Name + " done"})
	}
	var sr SplitResult
	e.post(t, "/v1/sessions/"+id+"/split", SplitRequest{Packs: pv.Packs, ParentMode: "plain"}, &sr)
	if len(sr.Lines) != 2 || sr.Split == "" {
		t.Fatalf("split %+v", sr)
	}
	for _, ln := range sr.Lines {
		e.idle(t, ln.Session, 1)
		row, err := e.h.Store().Session(ln.Session)
		if err != nil || row.Parent != id {
			t.Fatalf("line %s row %+v %v", ln.Session, row, err)
		}
		// The line starts from its pack, not the whole history.
		lh, _ := e.h.Store().History(ln.Session)
		first := ""
		for _, m := range lh {
			first += m.Text() + "\n"
			for _, b := range m.Content {
				first += b.Text + "\n"
			}
		}
		if !strings.Contains(first, "[Paddock handoff] This conversation is one line") || strings.Contains(first, secret) {
			t.Fatalf("line %s history: %q", ln.Session, first)
		}
	}
	if !strings.Contains(firstText(e, sr.Lines[0].Session), "light and dark") {
		t.Errorf("edited goal not in the line's context")
	}

	// The parent lists its lines and keeps a split_out card.
	var got []SplitLine
	e.get(t, "/v1/sessions/"+id+"/splits", &got)
	if len(got) != 2 || got[0].ParentMode != "plain" || got[0].Card == "" {
		t.Fatalf("splits %+v", got)
	}

	// Rejoin the conversations only: a digest joins the parent.
	var rj RejoinResult
	e.post(t, "/v1/sessions/"+id+"/rejoin", RejoinRequest{Code: "none", Conversation: "summary"}, &rj)
	if len(rj.Lines) != 2 || rj.Digest == "" || rj.Merge != nil {
		t.Fatalf("rejoin %+v", rj)
	}
	e.get(t, "/v1/sessions/"+id+"/splits", &got)
	for _, ln := range got {
		if !ln.Rejoined {
			t.Errorf("line %s not marked rejoined", ln.Session)
		}
	}
}

// firstText is a session's whole current history as text.
func firstText(e *env, id string) string {
	h, _ := e.h.Store().History(id)
	var b strings.Builder
	for _, m := range h {
		for _, c := range m.Content {
			b.WriteString(c.Text)
			b.WriteByte('\n')
		}
	}
	return b.String()
}

func TestWhyZh(t *testing.T) {
	for in, want := range map[string]string{
		"docs work suits claude":                           "文档类工作适合 claude",
		"codex not usable here; quota is tight everywhere": "codex 在这里用不了；各处额度都紧张",
		"ui work suits agy; runs on box":                   "界面类工作适合 agy；在 box 上运行",
		"模型给的理由":                                           "模型给的理由",
	} {
		if got := whyZh(in); got != want {
			t.Errorf("whyZh(%q) = %q, want %q", in, got, want)
		}
	}
}

// Split by items: a line per item, each a worker of the team the session
// now leads.
func TestSplitItems(t *testing.T) {
	repo := gitRepo(t)
	e := newEnv(t)
	ctx := context.Background()
	meta, err := e.m.Create(ctx, agentd.CreateRequest{Agent: "fake", Dir: repo, Worktree: true, AutoApprove: true})
	if err != nil {
		t.Fatal(err)
	}
	e.m.Prompt(ctx, meta.ID, turnScript(acptest.Step{Write: "a.txt", Content: "one"}))
	e.idle(t, meta.ID, 1)
	var sp team.OpResult
	e.post(t, "/v1/sessions/"+meta.ID+"/split", SplitRequest{Items: []string{"the UI", "the tests"}, Agent: "fake"}, &sp)
	if len(sp.Sessions) != 2 {
		t.Fatalf("split %+v", sp)
	}
	lead, _ := e.h.Store().Session(meta.ID)
	part, _ := e.h.Store().Session(sp.Sessions[0])
	if lead.Team == "" || part.Team != lead.Team || part.Role != "worker" || part.Origin != "split" || part.Parent != lead.ID {
		t.Errorf("split rows lead=%+v part=%+v", lead, part)
	}
}
