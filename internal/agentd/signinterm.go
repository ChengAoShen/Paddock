package agentd

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"paddock/internal/netproxy"
	"paddock/internal/providers"
)

// signInTerminal starts a machine terminal that runs a program's own
// login command (providers.ProgramHome.Login) with the program's
// variable set to req.Home: a sign-in home Paddock made for a new account
// of kind req.SignIn (the gateway's sign-in, signin.State). Only that
// command runs, and only in a home under <Paddock home>/accounts/<kind>/.
// The gateway's sign-in watches the home and adds the account once the
// program has written its sign-in there.
func (m *Manager) signInTerminal(id string, req TermRequest) (TermInfo, error) {
	h := providers.ProgramHomeKind(req.SignIn)
	if h == nil || len(h.Login) == 0 {
		return TermInfo{}, badRequest(fmt.Errorf("no sign-in for %q", req.SignIn))
	}
	home := filepath.Clean(req.Home)
	if !signInHomeOf(m.opts.Home, req.SignIn, home) {
		return TermInfo{}, badRequest(errors.New("a sign-in runs only in a home Paddock made for it"))
	}
	if st, err := os.Stat(home); err != nil || !st.IsDir() {
		return TermInfo{}, badRequest(fmt.Errorf("%s is not a folder", home))
	}
	bin, err := exec.LookPath(h.Login[0])
	if err != nil {
		return TermInfo{}, badRequest(fmt.Errorf("%s is not installed on this machine (%s)", h.Name, h.Login[0]))
	}
	dir, err := os.UserHomeDir()
	if err != nil {
		return TermInfo{}, err
	}
	env := termEnv([]string{h.Variable() + "=" + home}, "")
	t, _, err := m.startTerm(TermInfo{Session: id, Name: req.Name, Kind: TermShell, Command: bin, Args: h.Login[1:], Dir: dir, Cols: req.Cols, Rows: req.Rows},
		netproxy.Apply(env, m.opts.Gateway), nil)
	if err != nil {
		return TermInfo{}, err
	}
	return t.Info(), nil
}

// signInHomeOf: home is one of kind's homes under paddock's accounts
// folder (<paddock>/accounts/<kind>/<name>).
func signInHomeOf(paddock, kind, home string) bool {
	root := filepath.Join(paddock, "accounts", kind) + string(filepath.Separator)
	return paddock != "" && strings.HasPrefix(home, root) && !strings.Contains(strings.TrimPrefix(home, root), string(filepath.Separator)) &&
		providers.IsManagedHome(paddock, home)
}
