package signin

// Claude: Claude Code's own `claude auth login`, run in the background
// with CLAUDE_CONFIG_DIR the new home. Paddock is the browser it is given
// (BROWSER, TookOpenedURL), so it gets the page to open; when that page
// shows a code, the code pasted is typed into the login's stdin.

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudebridge"
	"paddock/internal/netproxy"
	"paddock/internal/proc"
)

// OpenedURLEnv names the file the browser Claude Code is given writes the
// page it was asked to open to.
const OpenedURLEnv = "PADDOCK_OPENED_URL"

// ClaudeBrowser is the program given to `claude auth login` as BROWSER:
// Paddock itself, which TookOpenedURL turns into writing the page down.
// A var so tests can give a script.
var ClaudeBrowser = func() string {
	exe, _ := os.Executable()
	return exe
}

// TookOpenedURL is Paddock run as the browser of a `claude auth login`
// it started: the page is written down, and nothing else should run.
// Call it first thing in main.
func TookOpenedURL(args []string) bool {
	f := os.Getenv(OpenedURLEnv)
	if f == "" || len(args) != 1 || !strings.HasPrefix(args[0], "https://") {
		return false
	}
	_ = os.WriteFile(f, []byte(args[0]), 0o600)
	return true
}

// LinkWait is how long `claude auth login` has to give its page.
var LinkWait = 30 * time.Second

// claudeFind finds Claude Code; a var for tests.
var claudeFind = claudebridge.Find

type claudeRun struct {
	mu   sync.Mutex
	in   io.WriteCloser // where the page's code is typed
	port string         // where it waits for the browser
}

var (
	ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(\x07|\x1b\\)`)
	linkRE = regexp.MustCompile(`https://\S+`)
)

// claudeEnv is env for a Claude Code signing in to dir: nothing that
// would point it at another config, account or gateway.
func claudeEnv(env []string, dir, opened string) []string {
	out := make([]string, 0, len(env)+3)
	for _, kv := range env {
		k, _, _ := strings.Cut(kv, "=")
		switch {
		case k == "CLAUDE_CONFIG_DIR", k == "CLAUDE_SECURESTORAGE_CONFIG_DIR", k == "CLAUDECODE",
			k == "CLAUDE_CODE_ENTRYPOINT", k == "CLAUDE_CODE_OAUTH_TOKEN", k == "BROWSER", k == OpenedURLEnv,
			strings.HasPrefix(k, "ANTHROPIC_"):
			continue
		}
		out = append(out, kv)
	}
	return append(out, "CLAUDE_CONFIG_DIR="+dir, "BROWSER="+ClaudeBrowser(), OpenedURLEnv+"="+opened)
}

func (f *flow) beginClaude() error {
	bin, err := claudeFind()
	if err != nil {
		return errors.New("Claude Code isn't installed. Install it, then try again.")
	}
	dir := f.home
	opened := filepath.Join(dir, ".opened-url")
	ctx, cancel := context.WithCancel(context.Background())
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "auth", "login", "--claudeai"))
	cmd.Dir = dir
	cmd.Env = claudeEnv(netproxy.Apply(os.Environ()), dir, opened)
	cmd.WaitDelay = 2 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		cancel()
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		cancel()
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		cancel()
		return err
	}
	run := &claudeRun{in: in}
	f.mu.Lock()
	f.stop, f.claude = cancel, run
	f.mu.Unlock()

	printed := make(chan string, 1)
	exited := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(out)
		var last string
		for sc.Scan() {
			line := strings.TrimSpace(ansiRE.ReplaceAllString(sc.Text(), ""))
			if u := linkRE.FindString(line); u != "" {
				select {
				case printed <- u:
				default:
				}
				continue
			}
			if line = strings.TrimSpace(strings.TrimPrefix(line, "Paste code here if prompted >")); line != "" {
				last = line
			}
		}
		err := cmd.Wait()
		cancel()
		_ = os.Remove(opened)
		msg := "claude auth login didn't finish"
		if last != "" {
			msg = last
		}
		if err == nil {
			info, rerr := claudebridge.ReadInfo(dir)
			if rerr == nil {
				f.mu.Lock()
				f.kept = !f.finished
				f.mu.Unlock()
				f.signedIn(info.Email)
				return
			}
			msg = "Claude Code signed in, but kept no account Paddock can read"
		}
		f.finish(State{State: "failed", Message: msg})
		exited <- msg
	}()

	// the page Claude Code opens comes back to it on this machine; when it
	// opens none, the one it prints shows a code to paste
	var link string
	grace := time.After(LinkWait)
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		if b, err := os.ReadFile(opened); err == nil && len(b) > 0 {
			u := strings.TrimSpace(string(b))
			run.mu.Lock()
			run.port = callbackPort(u)
			run.mu.Unlock()
			f.mu.Lock()
			f.st.URL, f.st.Paste = u, true
			f.mu.Unlock()
			return nil
		}
		select {
		case u := <-printed:
			link = u
			grace = time.After(3 * time.Second) // the page it opens may be on its way
		case msg := <-exited:
			return errors.New(msg)
		case <-grace:
			if link == "" {
				cancel()
				return errors.New("claude auth login gave no page to open")
			}
			f.mu.Lock()
			f.st.URL, f.st.Paste = link, true
			f.mu.Unlock()
			return nil
		case <-tick.C:
		}
	}
}

// callbackPort is the loopback port a Claude sign-in page sends the
// browser back to, "" when it sends it elsewhere.
func callbackPort(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	r, err := url.Parse(u.Query().Get("redirect_uri"))
	if err != nil {
		return ""
	}
	switch strings.ToLower(r.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return r.Port()
	}
	return ""
}

// pasteClaude types the code Claude's page shows into the login, or hands
// it the address a browser that couldn't reach it ended on.
func (f *flow) pasteClaude(text string) error {
	f.mu.Lock()
	run := f.claude
	f.mu.Unlock()
	if run == nil {
		return errors.New("this sign-in is over; start it again")
	}
	run.mu.Lock()
	port, in := run.port, run.in
	run.mu.Unlock()
	if u, err := url.Parse(text); err == nil && (u.Scheme == "http" || u.Scheme == "https") {
		if port == "" || u.Port() != port || u.Query().Get("code") == "" {
			return errors.New("that address isn't from this sign-in")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://localhost:"+port+u.RequestURI(), nil)
		if err != nil {
			return err
		}
		c := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		res, err := c.Do(req)
		if err != nil {
			return errors.New("Claude Code didn't take that address: " + err.Error())
		}
		res.Body.Close()
	} else if code, state, ok := strings.Cut(text, "#"); ok && code != "" && state != "" && !strings.ContainsAny(text, " \n") {
		if _, err := io.WriteString(in, text+"\n"); err != nil {
			return errors.New("the sign-in is over; start it again")
		}
	} else {
		return errors.New("paste the code Claude's page shows, or the address the browser ended on")
	}
	select {
	case <-f.done:
	case <-time.After(time.Minute):
		return nil // still finishing: the sign-in reads done when it is
	}
	if st := f.status(); st.State == "failed" {
		return errors.New(st.Message)
	}
	return nil
}
