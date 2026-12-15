package signin

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A program's own login, in a terminal the app opens: Paddock makes the
// home, says what to run there, and finishes once the program wrote its
// sign-in (the terminal is played here by writing the file).
func TestTerminalSignIn(t *testing.T) {
	m, a, home := manager(t, false)
	old := SignInPoll
	SignInPoll = 10 * time.Millisecond
	defer func() { SignInPoll = old }()
	t.Setenv("KIMI_CODE_HOME", t.TempDir())
	st, err := m.Start("home-kimi")
	if err != nil {
		t.Fatal(err)
	}
	if !st.Terminal || st.Program != "kimi" || !slices.Equal(st.Login, []string{"kimi", "login"}) || st.Var != "KIMI_CODE_HOME" ||
		filepath.Dir(st.Home) != filepath.Join(home, "accounts", "home-kimi") {
		t.Fatalf("state %+v", st)
	}
	// its conversations are shared with the own home before it signs in
	if _, err := os.Lstat(filepath.Join(st.Home, "sessions")); err != nil {
		t.Errorf("sessions not shared: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(st.Home, "credentials"), 0o700); err != nil {
		t.Fatal(err)
	}
	got, _ := m.Wait(st.ID, 5*time.Second)
	if got.State != "done" {
		t.Fatalf("state %+v", got)
	}
	if len(a.homes) != 1 || a.homes[0] != "home-kimi:"+st.Home {
		t.Errorf("added %v", a.homes)
	}
	if _, err := m.Start("home-nothing"); err == nil {
		t.Error("an unknown kind started")
	}
}
