package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/egoist/mygo"

	"paddock/app/client"
	"paddock/internal/claudebridge"
	"paddock/internal/config"
)

// Signing in to one more account of a subscription: a terminal runs the
// agent's own sign-in with a fresh home under <Paddock home>/accounts/
// (CLAUDE_CONFIG_DIR for Claude Code, CODEX_HOME for Codex). When the
// window closes, a home that got a sign-in joins the gateway's pool; an
// empty one is removed.

// accountLogin is how each subscription signs in.
var accountLogin = map[string]struct {
	env     string
	command []string
	title   [2]string
}{
	"claude": {"CLAUDE_CONFIG_DIR", []string{"claude"}, [2]string{"Sign in to another Claude account", "登录另一个 Claude 账号"}},
	"codex":  {"CODEX_HOME", []string{"codex", "login"}, [2]string{"Sign in to another ChatGPT account", "登录另一个 ChatGPT 账号"}},
}

// signedIn says whether home holds a sign-in of kind.
func signedIn(kind, home string) bool {
	switch kind {
	case "claude":
		_, err := claudebridge.ReadInfo(home)
		return err == nil
	case "codex":
		_, err := os.Stat(filepath.Join(home, "auth.json"))
		return err == nil
	}
	return false
}

// AddAccount opens the sign-in terminal for kind; done reports the
// outcome in a sentence for the user.
func (nuiBackend) AddAccount(kind string, done func(msg string)) error {
	how, ok := accountLogin[kind]
	if !ok {
		return fmt.Errorf("no sign-in for %q", kind)
	}
	if desktop == nil || terminals == nil {
		return errNoTerminal
	}
	home := filepath.Join(config.Home(), "accounts", kind, time.Now().UTC().Format("20060102-150405"))
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	finish := func() {
		if !signedIn(kind, home) {
			_ = os.RemoveAll(home)
			done(tr("Not signed in: nothing was added.", "没有登录，未添加账号。"))
			return
		}
		rs, ok := data.source().(client.AccountsRescanner)
		if !ok {
			done(tr("Signed in. Restart Paddock to add the account to the pool.", "已登录。重启 Paddock 后账号会加入额度池。"))
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		added, restart, err := rs.RescanAccounts(ctx)
		switch {
		case err != nil || restart:
			done(tr("Signed in. Restart Paddock to add the account to the pool.", "已登录。重启 Paddock 后账号会加入额度池。"))
		case added == 0:
			done(tr("That account is already in the pool.", "这个账号已经在额度池里了。"))
		default:
			done(tr("Account added to the pool.", "账号已加入额度池。"))
		}
	}
	mygo.RunOnMain(func() {
		desktop.openLoginTerminal(tr(how.title[0], how.title[1]), termSpec{Command: how.command, Env: []string{how.env + "=" + home}}, finish)
	})
	return nil
}

// openLoginTerminal runs spec in a tab of the terminal panel; finish
// runs once when the tab (or the window it popped out to) closes; the
// program exiting cleanly closes it.
func (d *desktopShell) openLoginTerminal(title string, spec termSpec, finish func()) {
	d.mu.Lock()
	d.shells++
	key := fmt.Sprintf("login/%d", d.shells)
	d.mu.Unlock()
	d.present(key, title, &termWindow{onClose: finish}, spec, nil)
}
