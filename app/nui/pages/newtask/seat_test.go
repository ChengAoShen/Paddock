package newtask_test

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/nui"
)

// A step's program and model are the seat picker every place shares: a
// program chosen from its menu is written into the step, and the model
// menu lists, after the program's own, what needs another program.
func TestStepSeatPicker(t *testing.T) {
	a, _ := newApp(t, "/new")
	tt := ui.NewTester(a.View, 1440, 1600)
	frames(tt, 3)
	if err := tt.Click("Pipeline"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if err := tt.Click("Program"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 2)
	if err := tt.ChooseMenuItem("Kimi CLI"); err != nil {
		t.Fatalf("%v: %q", err, tt.Menu())
	}
	frames(tt, 3)
	if !tt.HasText("Kimi CLI") {
		t.Fatalf("the step's program is not Kimi CLI: %q", tt.Texts())
	}
	if err := tt.Click("Model"); err != nil {
		t.Fatal(err)
	}
	frames(tt, 3)
	if !tt.HasText("Needs another program") {
		t.Errorf("no models of another program for Kimi: %q", tt.Texts())
	}
	shot(t, tt, "step-seat-menu-en-1440")
}

// Pictures of a pipeline step's settings in Chinese, wide and narrow:
// NUI_SHOTS=dir go test ./nui/pages/newtask -run TestStepSeatShots.
func TestStepSeatShots(t *testing.T) {
	if os.Getenv("NUI_SHOTS") == "" {
		t.Skip("NUI_SHOTS not set")
	}
	for _, w := range []int{1440, 520} {
		a, _ := newApp(t, "/new")
		a.SaveSettings(func(s *nui.Settings) { s.Language = "zh" })
		tt := ui.NewTester(a.View, w, 1700)
		frames(tt, 3)
		if err := tt.Click("流水线"); err != nil {
			t.Fatalf("%v: %q", err, tt.Texts())
		}
		frames(tt, 3)
		shot(t, tt, "step-seat-zh-"+itoa(w))
		if err := tt.Click("模型"); err == nil {
			frames(tt, 3)
			shot(t, tt, "step-seat-menu-zh-"+itoa(w))
		}
	}
}

func shot(t *testing.T, tt *ui.Tester, name string) {
	dir := os.Getenv("NUI_SHOTS")
	if dir == "" {
		return
	}
	tt.SetScale(2)
	tt.Frame()
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	png.Encode(f, tt.Image())
}

func itoa(n int) string {
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
