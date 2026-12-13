package nui_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
	"paddock/app/nui/nuitest"
)

// The groups can advertise models that the standalone catalog omitted.
type tierPickerSource struct {
	*client.Mock
}

func (s tierPickerSource) Workspace(ctx context.Context) (*client.Workspace, error) {
	w, err := s.Mock.Workspace(ctx)
	if err == nil {
		w.Models = slices.DeleteFunc(slices.Clone(w.Models), func(m client.ModelInfo) bool { return !m.Group })
	}
	return w, err
}

func TestRoutingTierPicker(t *testing.T) {
	for _, lang := range []string{"en", "zh"} {
		t.Run(lang, func(t *testing.T) {
			src := tierPickerSource{client.NewMock(false)}
			b := nui.NewSourceBackend(src, nui.Platform{Sample: true})
			t.Cleanup(func() { b.Close() })
			a := nui.New(b, nui.Options{Start: "/routing", Sync: true})
			t.Cleanup(a.Close)
			a.SaveSettings(func(s *nui.Settings) { s.Language = lang })
			tt := ui.NewTester(a.View, 1440, 4000) // the groups are under the subscriptions
			tt.Frame()
			settle(tt)
			click := func(label string) {
				t.Helper()
				if err := tt.Click(label); err != nil {
					t.Fatal(err)
				}
				settle(tt)
			}
			rect := func(label string) ui.Rect {
				t.Helper()
				r, ok := tt.Find(label)
				if !ok {
					t.Fatalf("missing %q", label)
				}
				return r
			}
			customise := nui.T("Customise")
			light, standard, heavy := nui.T("Light tier"), nui.T("Standard tier"), nui.T("Heavy tier")
			search, automatic := nui.T("Search models"), nui.T("Automatic")
			click(customise)
			// The drawer's rows, by their pickers: the group's card behind the
			// drawer shows the same tier names.
			pick := func(tier string) ui.Rect { return rect(tier + " · " + nui.T("Model")) }
			rows := func() [3]ui.Rect { return [3]ui.Rect{pick(light), pick(standard), pick(heavy)} }
			before := rows()
			openLight := func() {
				click(light + " · " + nui.T("Model"))
			}
			countAutomatic := func() int {
				n := 0
				for _, label := range tt.Texts() {
					if label == automatic {
						n++
					}
				}
				return n
			}
			closed := countAutomatic()
			openLight()
			field := rect(search)
			if countAutomatic() != closed+1 {
				t.Errorf("opening the picker should add exactly one %q option", automatic)
			}
			if rows() != before || field.Y <= before[2].Y+before[2].H {
				t.Error("the popup overlaps or moves the other tiers")
			}
			if _, found := tt.Find(light + " · group/best"); found {
				t.Error("the picker offers a routing group")
			}
			rect(light + " · claude/claude-sonnet-5-5")
			rect(light + " · codex/gpt-6.2-sol")
			if dir := os.Getenv("NUI_SHOTS"); lang == "zh" && dir != "" {
				nuitest.SavePNG(t, filepath.Join(dir, "routing-tier-picker-zh.png"), tt.Image())
			}

			click(standard + " · " + nui.T("Model"))
			rect(standard + " · " + automatic)
			if _, found := tt.Find(light + " · " + automatic); found {
				t.Fatal("switching tiers left the Light picker open")
			}
			openLight()
			tt.Type("group/best")
			settle(tt)
			if _, found := tt.Find(nui.T("Use {0}", "group/best")); found {
				t.Fatal("the picker offers a typed routing group")
			}
			tt.Key(0, ui.KeyEscape)
			settle(tt)
			openLight()
			const model = "claude/claude-sonnet-5-5"
			tt.Type("sonnet")
			settle(tt)
			click(light + " · " + model)
			if tt.HasText(search) || rows() != before {
				t.Error("selecting a model should close the popup and keep the tier rows")
			}
			click(nui.T("Save"))
			a.Reload("workspace")
			settle(tt)
			rect(nui.T("Customised"))
			labels := tt.Texts()
			card := slices.Index(labels, nui.T("Customised"))
			tier := slices.Index(labels[card:], light) + card
			if tier < card || tier+1 >= len(labels) || labels[tier+1] != "claude-sonnet-5-5" {
				t.Fatal("the reloaded group/auto card did not show the Light pin")
			}
			w, err := src.Workspace(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			i := slices.IndexFunc(w.Groups, func(g client.Group) bool { return g.ID == "auto" })
			want := client.Tiers{Light: model, Standard: "group/balanced", Heavy: "group/best"}
			if i < 0 || w.Groups[i].Tiers == nil || *w.Groups[i].Tiers != want {
				t.Fatalf("saved groups = %+v, want auto tiers %+v", w.Groups, want)
			}
			click(customise)
			openLight()
			click(light + " · " + automatic)
			click(nui.T("Cancel"))
			click(customise)
			// The drawer's Light picker shows the model again.
			if ls := tt.Texts(); func() bool {
				i := slices.Index(ls, light+" · "+nui.T("Model"))
				return i < 0 || i+1 >= len(ls) || ls[i+1] != model
			}() {
				t.Fatalf("cancel did not restore %q on the Light tier", model)
			}
			openLight()
			click(light + " · " + automatic)
			click(nui.T("Save"))
			w, err = src.Workspace(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			i = slices.IndexFunc(w.Groups, func(g client.Group) bool { return g.ID == "auto" })
			want.Light = "group/fast"
			if i < 0 || w.Groups[i].Customised || w.Groups[i].Tiers == nil || *w.Groups[i].Tiers != want {
				t.Fatal("saving the last tier as Automatic did not reset group/auto")
			}
			if tt.HasText(nui.T("Customised")) {
				t.Fatal("the reset card still shows Customised")
			}
		})
	}
}
