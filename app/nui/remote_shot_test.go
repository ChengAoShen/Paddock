package nui_test

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// otherMachine is a remote Hub's source as a second computer sees it:
// the Hub's real answers, this machine named apart from the Hub's (both
// run on one Mac here).
type otherMachine struct{ *client.Live }

func (o otherMachine) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := o.Live.Workspace(ctx)
	if w != nil {
		cp := *w
		cp.Here = "Laptop"
		w = &cp
	}
	return w, err
}

// TestRemoteClientShots draws the pages of a client of a development Hub,
// as the Hub's own app and as another computer joined to it, for the
// remote display pass (PLAN-0.0.22 §5):
//
//	NUI_REMOTE_HUB=127.0.0.1:8535 NUI_SHOTS=<dir> go test ./nui -run TestRemoteClientShots
//
// NUI_REMOTE_HUB is the dev Hub's gateway address; its agent service is
// on the next port.
func TestRemoteClientShots(t *testing.T) {
	dir, hub := os.Getenv("NUI_SHOTS"), os.Getenv("NUI_REMOTE_HUB")
	if dir == "" || hub == "" {
		t.Skip("NUI_SHOTS and NUI_REMOTE_HUB not set")
	}
	host, port, _ := strings.Cut(hub, ":")
	p, _ := strconv.Atoi(port)
	gw, ad := "http://"+hub, "http://"+host+":"+strconv.Itoa(p+1)
	nui.SetLang("zh")
	for _, side := range []string{"hub", "remote"} {
		var src client.Source
		if side == "hub" {
			src = client.NewLive(client.LiveOptions{Gateway: gw, Agentd: ad, Kind: "live"})
		} else {
			src = otherMachine{client.NewHub(client.HubOptions{Name: "Dev Hub", Gateway: gw, Agentd: ad, Transport: http.DefaultTransport,
				Link: func() (string, string) { return "lan", "full" }})}
		}
		b := nui.NewSourceBackend(src, nui.Platform{ShellVersion: "test"})
		t.Cleanup(func() { b.Close() })
		a := nui.New(b, nui.Options{Start: "/home", Sync: true})
		t.Cleanup(a.Close)
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		w, err := src.Workspace(context.Background())
		if err != nil || len(w.Agents) == 0 {
			t.Fatalf("%s: no workspace from the dev Hub: %v", side, err)
		}
		lead := ""
		for _, ag := range w.Agents {
			if ag.Role == client.RoleLead && ag.Status != client.StatusStopped && lead == "" {
				lead = ag.ID
			}
		}
		proj := ""
		for _, pr := range w.Projects {
			if pr.Name == "shop" {
				proj = pr.ID
			}
		}
		pages := []string{"/home", "/board", "/board?project=" + proj, "/board?project=" + nui.NoProject, "/sessions", "/session/" + lead, "/devices", "/settings?section=storage"}
		for _, path := range pages {
			name := side + "-" + strings.NewReplacer("/", "-", "?", "-", "=", "-", ":", "", ".", "").Replace(strings.TrimPrefix(path, "/"))
			if len(name) > 60 {
				name = name[:60]
			}
			a.Go(path)
			tt := ui.NewTesterWith(a.View, 1440, 900, ui.TesterOptions{})
			tt.SetScale(2)
			for range 6 {
				tt.Frame()
				time.Sleep(50 * time.Millisecond)
			}
			shot(t, tt, filepath.Join(dir, name+".png"))
			if side == "remote" && (path == "/home" || path == "/board" || path == "/session/"+lead) {
				pt := ui.NewTesterWith(a.PhoneView(path), 393, 852, ui.TesterOptions{})
				pt.SetScale(2)
				for range 6 {
					pt.Frame()
					time.Sleep(50 * time.Millisecond)
				}
				shot(t, pt, filepath.Join(dir, name+"-phone.png"))
			}
		}
	}
}
