package board

import (
	"context"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

type emptyBoardSource struct {
	*client.Mock
	withProject bool
}

func (s emptyBoardSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	w.Tasks, w.Agents, w.Attention = nil, nil, nil
	if !s.withProject {
		w.Projects = nil
	}
	return w, err
}

func TestEmptyBoardNewNavigates(t *testing.T) {
	for _, tc := range []struct {
		name, start, want string
		withProject       bool
	}{
		{"no projects", "/board", "/new", false},
		{"project without tasks", "/board?project=web", "/new?project=web", true},
	} {
		for _, label := range []string{"New", "New task"} {
			t.Run(tc.name+"/"+label, func(t *testing.T) {
				client.SetLanguage("en", true)
				nui.SetLang("en")
				b := nui.NewSourceBackend(emptyBoardSource{client.NewMock(false), tc.withProject}, nui.Platform{Sample: true, ShellVersion: "test"})
				t.Cleanup(func() { b.Close() })
				a := nui.New(b, nui.Options{Start: tc.start, Sync: true})
				t.Cleanup(a.Close)
				tt := ui.NewTester(a.View, 1440, 900)
				for range 5 {
					tt.Frame()
				}
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				tt.Frame()
				if got := a.Router.Location(); got != tc.want {
					t.Fatalf("route = %q, want %q", got, tc.want)
				}
			})
		}
	}
}
