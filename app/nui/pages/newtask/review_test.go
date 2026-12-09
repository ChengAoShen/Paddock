package newtask_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/nui"
)

// The "Implement + review loop" card is gone; a team has "Review the work
// when done": off by default, on with a reviewer of another vendor's
// program, and the team asked has the rule.
func TestReviewWhenDoneSwitch(t *testing.T) {
	_, src, tt := newRecorded(t)
	if tt.HasText("Implement + review loop") {
		t.Fatal("the review loop card is still offered")
	}
	if err := tt.Click("Lead + workers"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if tt.HasText("Reviewer") {
		t.Fatal("the switch is on by default without an advisor")
	}
	if err := tt.Click("Review the work when done"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if !tt.HasText("Reviewer") {
		t.Fatalf("no reviewer row: %q", tt.Texts())
	}
	typeInto(t, tt, "What should the agents do? Screenshots welcome", "Add passkey sign-in")
	if err := tt.Click("Start"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if len(src.made) != 1 {
		t.Fatalf("asked %d tasks", len(src.made))
	}
	r := src.made[0].Review
	if r == nil || r.By.Program == "" || r.By.Program == src.made[0].Members[0].Program || r.Rounds != client.DefaultReviewRounds {
		t.Fatalf("rule %+v (lead %s)", r, src.made[0].Members[0].Program)
	}
}

// Pictures in Chinese (REVIEW_SHOTS=dir): the switch on, wide and narrow.
func TestReviewSwitchShots(t *testing.T) {
	dir := os.Getenv("REVIEW_SHOTS")
	if dir == "" {
		t.Skip("REVIEW_SHOTS not set")
	}
	for _, w := range []int{1440, 520} {
		nui.SetLang("zh")
		client.Language, client.EnglishRoles = "zh", false
		a, _ := newApp(t, "/new")
		a.SaveSettings(func(st *nui.Settings) { st.Language = "zh" })
		tt := ui.NewTester(a.View, w, map[int]int{1440: 1600, 520: 2300}[w])
		tt.SetScale(2)
		frames(tt, 3)
		_ = tt.Click(nui.T("Lead + workers"))
		frames(tt, 2)
		if r, ok := tt.Find(nui.T("Review the work when done")); ok && r.Y > 1000 {
			tt.Wheel(float32(w)/2, 800, 0, r.Y-700)
			frames(tt, 5)
		}
		if err := tt.Click(nui.T("Review the work when done")); err != nil {
			t.Fatal(err)
		}
		frames(tt, 3)
		f, err := os.Create(filepath.Join(dir, "newtask-switch-"+map[int]string{1440: "wide", 520: "narrow"}[w]+".png"))
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, tt.Image()); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	nui.SetLang("en")
	client.Language, client.EnglishRoles = "en", true
}
