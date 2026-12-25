package quotas

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// orderSample is a joined machine's view of a Hub's pool like the owner's
// (2026-12-09): provs subscriptions with two accounts each, signed in
// through Paddock, and three own logins of this machine kept out. usage:
// the Hub has read their windows; else it has not yet, or (failed) it
// could not.
type orderSample struct {
	*sample.Mock
	provs         int
	usage, failed bool
}

func (s *orderSample) SetStrategy(context.Context, string, string) error { return nil }

func (s *orderSample) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if w == nil {
		return w, err
	}
	cp := *w
	cp.Source, cp.Hub.Name, cp.Hub.Perm = "hub", "ChengAos-Mac-Mini.local", "full"
	kinds := []struct{ id, kind, icon string }{{"codex", "codex", "openai"}, {"claude", "claude", "claude"}, {"antigravity", "antigravity", "antigravity"}, {"copilot", "copilot", "github"}}
	people := []string{"leonardo.example@icloud.com", "researcher@uh.example.edu"}
	cp.Accounts = nil
	for i := 0; i < s.provs; i++ {
		k := kinds[i]
		for j, who := range people {
			a := client.Account{ID: fmt.Sprintf("%s/%d", k.id, j), Provider: k.id, Kind: k.kind, Icon: k.icon, Label: who, Plan: "team",
				Category: "subscription", Removable: true, Key: fmt.Sprint(i, j)}
			if s.usage {
				a.Windows = []client.QuotaWindow{{Kind: "5h", UsedPercent: float64(36 * j), ResetAt: time.Now().Add(3 * time.Hour)},
					{Kind: "week", UsedPercent: float64(9 + 31*j), ResetAt: time.Now().Add(50 * time.Hour)}}
			} else if s.failed && j == 1 {
				a.Error = "usage: HTTP 401: token expired"
			}
			cp.Accounts = append(cp.Accounts, a)
		}
	}
	cp.OwnLogins = []client.OwnLogin{
		{Provider: "codex", Kind: "codex", Label: "leonardo.example@icloud.com"},
		{Provider: "claude", Kind: "claude", Label: "chengao.example@catvinci.com"},
		{Provider: "antigravity", Kind: "antigravity", Label: "chengaoshen.example2002@gmail.com"},
	}
	return &cp, err
}

// The account order with one, two and four subscriptions of several
// accounts, with usage and without; pictures with NUI_SHOTS=<dir>.
func TestOrder(t *testing.T) {
	for _, x := range []struct {
		name          string
		provs         int
		usage, failed bool
	}{{"p1", 1, true, false}, {"p2", 2, true, false}, {"p4", 4, true, false}, {"p2-nousage", 2, false, false}, {"p2-failed", 2, false, true}} {
		for _, width := range []float32{1440, 1000} {
			name := fmt.Sprint(x.name, "-", width)
			t.Run(name, func(t *testing.T) {
				a, _ := nuitest.App(t, &orderSample{Mock: sample.New(false), provs: x.provs, usage: x.usage, failed: x.failed}, "zh", "/quotas")
				tt := nuitest.Window(t, a.View, width, 1000)
				nuitest.Want(t, tt, nui.T("Account order"))
				nuitest.Shot(t, tt, os.Getenv("NUI_SHOTS"), "order-"+name)
			})
		}
	}
}
