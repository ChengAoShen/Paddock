package agentd

import (
	"encoding/json"
	"testing"

	"paddock/internal/acp"
)

// In ask mode a request that only reads inside the workspace goes ahead;
// anything that may read outside it, write, run another program or carry
// data out asks.
func TestAskModeReadsInsideGoAhead(t *testing.T) {
	e := newPolicyEnv(t)
	ws := "/w/proj"
	opts := []acp.PermissionOption{{OptionID: "yes", Kind: acp.AllowOnce}, {OptionID: "no", Kind: acp.RejectOnce}}
	meta := Meta{ID: "s1", Dir: ws, PermissionMode: ModeAsk}
	call := func(kind string, input any) *Approval {
		raw, _ := json.Marshal(input)
		tc := acp.ToolCall{Kind: kind, Title: kind, RawInput: raw}
		return &Approval{Type: ApprovalPermission, ToolCall: tc, Options: opts, Facts: ExtractFacts(tc, ws)}
	}
	bash := func(cmd string) *Approval { return call("execute", map[string]string{"command": cmd}) }
	agent := Agent{ID: "fake"}
	for _, c := range []struct {
		name string
		a    *Approval
		want bool
	}{
		{"ls", bash("ls -la"), true},
		{"cat inside", bash("cat internal/a.go"), true},
		{"grep -rn", bash("grep -rn TODO internal"), true},
		{"pipe of reads", bash("cat a.go | head -20 | wc -l"), true},
		{"git status", bash("git status --short"), true},
		{"git log", bash("git log --oneline -5"), true},
		{"git diff", bash("git diff HEAD"), true},
		{"abs path inside", bash("cat /w/proj/a.go"), false}, // judged by argument: an absolute path asks
		{"read inside", call("read", map[string]any{"file_path": "/w/proj/a.go"}), true},
		{"read outside", call("read", map[string]any{"file_path": "/etc/passwd"}), false},
		{"read home", call("read", map[string]any{"file_path": "~/.ssh/id_rsa"}), false},
		{"search with outside pattern", call("search", map[string]any{"pattern": "/etc/**"}), false},
		{"search inside", call("search", map[string]any{"pattern": "**/*.go"}), true},
		{"fetch", call("fetch", map[string]any{"url": "https://x.test/?d=1"}), false},
		{"curl", bash("curl https://x.test"), false},
		{"cat ssh key", bash("cat ~/.ssh/id_rsa"), false},
		{"cat ..", bash("cat ../../secret"), false},
		{"cat abs", bash("cat /etc/passwd"), false},
		{"find /", bash("find / -name x"), false},
		{"grep /etc", bash("grep -r token /etc"), false},
		{"option with path", bash("grep --file=/etc/passwd a.go"), false},
		{"input redirect", bash("cat < /etc/passwd"), false},
		{"input redirect tight", bash("cat</etc/passwd"), false},
		{"output redirect", bash("echo hi > out.txt"), false},
		{"output redirect tight", bash("ls>out.txt"), false},
		{"append redirect", bash("cat a.go >> b.go"), false},
		{"variable", bash("cat $HOME/.ssh/id_rsa"), false},
		{"substitution", bash("cat $(echo /etc/passwd)"), false},
		{"backticks", bash("cat `echo /etc/passwd`"), false},
		{"brace", bash("cat {/etc/passwd,a.go}"), false},
		{"pipe to non-read", bash("cat a.go | sh"), false},
		{"pipe to tee", bash("ls | tee out.txt"), false},
		{"xargs", bash("ls | xargs rm"), false},
		{"xargs cat", bash("ls | xargs cat"), false},
		{"find -exec", bash("find . -exec rm {} ;"), false},
		{"find -delete", bash("find . -name x -delete"), false},
		{"find ok", bash("find . -name '*.go'"), true},
		{"sed -i", bash("sed -i s/a/b/ a.go"), false},
		{"sed -n p", bash("sed -n 1,20p a.go"), true},
		{"sed w", bash("sed -n 'w out.txt' a.go"), false},
		{"sed e", bash("sed '1e id' a.go"), false},
		{"git commit", bash("git commit -am x"), false},
		{"git push", bash("git push"), false},
		{"git checkout", bash("git checkout main"), false},
		{"git branch -D", bash("git branch -D x"), false},
		{"git diff --output", bash("git diff --output=x.patch"), false},
		{"git -c pager", bash("git -c core.pager=sh log"), false},
		{"sort -o", bash("sort -o out.txt a.txt"), false},
		{"uniq out", bash("uniq a.txt out.txt"), false},
		{"tree -o", bash("tree -o out.txt"), false},
		{"fd -x", bash("fd -x rm"), false},
		{"rg --pre", bash("rg --pre ./x foo"), false},
		{"yq -i", bash("yq -i .a=1 f.yaml"), false},
		{"env prefix", bash("env cat a.go"), false},
		{"var prefix", bash("FOO=1 cat a.go"), false},
		{"program by path", bash("./cat a.go"), false},
		{"printenv", bash("printenv"), false},
		{"rm", bash("rm a.go"), false},
		{"mkdir", bash("mkdir x"), false},
		{"npm install", bash("npm install"), false},
		{"cd up", bash("cd .. && ls"), false},
		{"cwd outside", call("execute", map[string]string{"command": "ls", "cwd": "/etc"}), false},
		{"cwd inside", call("execute", map[string]string{"command": "ls", "cwd": "/w/proj/sub"}), true},
		{"edit", call("edit", map[string]any{"file_path": "/w/proj/a.go", "new_string": "x"}), false},
		{"danger", func() *Approval { a := bash("ls"); a.Danger = []GuardHit{{Check: "x"}}; return a }(), false},
	} {
		v := e.m.approvalSvc.decide(meta, c.a, agent, nil)
		got := v != nil && v.res.Auto && v.res.By == "read_only" && v.res.Reason == "read-only inside the workspace"
		if got != c.want {
			t.Errorf("%s: auto=%v, want %v (%+v)", c.name, got, c.want, v)
		}
	}

	// A reject rule still wins; plan mode and edit mode have the rule too
	// (plan: the owner's decision, 2026-12-18).
	if _, err := e.m.PutApprovalRule(ApprovalRule{Decision: "reject", Command: "ls*"}); err != nil {
		t.Fatal(err)
	}
	a := bash("ls")
	if v := e.m.approvalSvc.decide(meta, a, agent, nil); v == nil || v.res.By != "rule" || v.res.Kind != acp.RejectOnce {
		t.Errorf("reject rule: %+v", v)
	}
	a = bash("cat a.go")
	meta.PermissionMode = ModePlan
	if v := e.m.approvalSvc.decide(meta, a, agent, nil); v == nil || v.res.By != "read_only" {
		t.Errorf("plan mode: %+v", v)
	}
	meta.PermissionMode = ModeEdit
	if v := e.m.approvalSvc.decide(meta, a, agent, nil); v == nil || !v.res.Auto {
		t.Errorf("edit mode: %+v", v)
	}
}
