// Package signinimport finds the agent sign-ins of a machine and moves one,
// when asked, into the Hub's pool: there is one pool, on the Hub, and a
// sign-in made on another machine of the network joins it only when
// someone with full permission says so.
//
// Discover reports what a machine is signed in to, identity only: the
// program, the account as its CLI shows it, the plan where known, and a
// hashed identity (Key) to tell whether the pool has that account
// already. Never a token.
//
// Export reads, on the source machine, only the files that hold one
// program's sign-in (Files: a fixed set per program, nothing else of the
// home) and only the account asked for. The Hub checks what arrives
// (Check) and keeps it as a sign-in home of its own (WriteHome), as if it
// had been signed in there: the source's sign-in is left as it is, and
// signing out on the Hub deletes the Hub's copy only.
//
// Which programs can move:
//
//   - codex: ~/.codex/auth.json ($CODEX_HOME), a file on every platform;
//   - copilot: the GitHub sign-in in ~/.config/github-copilot's apps.json
//     or hosts.json, copied as an apps.json holding that account alone;
//   - claude: never copied. On macOS Claude Code keeps the credential in
//     the Keychain, so there is no file to hand over; and wherever it is
//     a file, Claude Code renews it as it runs, so two machines with one
//     copy sign each other out. Its button signs in on the Hub instead.
//
// Other programs with sign-ins of their own (Gemini CLI, Antigravity,
// Grok) are not reported: the Hub reads only its own default sign-in for
// them and keeps no extra homes they could be added to.
package signinimport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"paddock/internal/claudeauth"
	"paddock/internal/providers"
)

// Found is an agent sign-in on a machine: who, never a token.
type Found struct {
	Kind    string `json:"kind"`           // codex | claude | copilot
	Account string `json:"account"`        // as the CLI shows it: an email or a login
	Plan    string `json:"plan,omitempty"` // where the sign-in says
	Key     string `json:"key"`            // Key(kind, identity)
	// Copy: its files can be copied to the Hub; otherwise it is signed
	// in to on the Hub (claude).
	Copy bool `json:"copy,omitempty"`
}

// Key is the hashed identity a sign-in is compared by (see
// providers.Identifier); "" for none.
func Key(kind, identity string) string {
	if identity == "" {
		return ""
	}
	sum := sha256.Sum256([]byte("paddock/signin\x00" + kind + "\x00" + identity))
	return hex.EncodeToString(sum[:12])
}

// Files are the files that hold a program's sign-in, the only ones
// Export reads and the only names Check accepts.
var Files = map[string][]string{
	"codex":   {"auth.json"},
	"copilot": {"apps.json"},
}

// MaxFile is the largest sign-in file accepted (they are a few KB).
const MaxFile = 64 << 10

// Discover lists this machine's agent sign-ins (codex, claude, copilot),
// read where each CLI keeps its own.
func Discover() []Found {
	out := []Found{}
	if email, plan, id, err := providers.CodexHomeWho(providers.CodexHome()); err == nil {
		out = append(out, Found{Kind: "codex", Account: orID(email, id), Plan: plan, Key: Key("codex", id), Copy: true})
	}
	if in, err := claudeauth.ReadInfo(""); err == nil && in.Account != "" {
		out = append(out, Found{Kind: "claude", Account: orID(in.Email, in.Account), Plan: in.Plan, Key: Key("claude", in.Account)})
	}
	seen := map[string]bool{}
	var users []string
	for _, user := range providers.CopilotTokens(providers.CopilotDir()) {
		u := strings.ToLower(user)
		if u != "" && !seen[u] {
			seen[u] = true
			users = append(users, user)
		}
	}
	sort.Strings(users)
	for _, user := range users {
		out = append(out, Found{Kind: "copilot", Account: user, Key: Key("copilot", strings.ToLower(user)), Copy: true})
	}
	return out
}

func orID(name, id string) string {
	if name != "" {
		return name
	}
	return id
}

var cached struct {
	sync.Mutex
	at  time.Time
	val []Found
}

// Recent is Discover, read again at most every 30 seconds: a machine's
// report to the Hub asks for it every few.
func Recent() []Found {
	cached.Lock()
	defer cached.Unlock()
	if cached.val == nil || time.Since(cached.at) > 30*time.Second {
		cached.val, cached.at = Discover(), time.Now()
	}
	return append([]Found(nil), cached.val...)
}

// Bundle is one sign-in on its way to the Hub: the files that hold it,
// by name. Files are []byte, base64 in JSON.
type Bundle struct {
	Kind    string            `json:"kind"`
	Key     string            `json:"key"`
	Account string            `json:"account,omitempty"`
	Files   map[string][]byte `json:"files"`
}

// ErrNotFound: this machine has no such sign-in (any more).
var ErrNotFound = errors.New("that sign-in is not on this machine any more")

// Export reads the sign-in of kind whose Key is key: only its program's
// sign-in files, and of those only that account.
func Export(kind, key string) (*Bundle, error) {
	var found *Found
	for _, f := range Discover() {
		if f.Kind == kind && f.Key == key {
			found = &f
			break
		}
	}
	if found == nil {
		return nil, ErrNotFound
	}
	if !found.Copy {
		return nil, fmt.Errorf("a %s sign-in is not copied; sign in on the Hub instead", kind)
	}
	b := &Bundle{Kind: kind, Key: key, Account: found.Account, Files: map[string][]byte{}}
	switch kind {
	case "codex":
		data, err := readSmall(filepath.Join(providers.CodexHome(), "auth.json"))
		if err != nil {
			return nil, err
		}
		b.Files["auth.json"] = data
	case "copilot":
		data, err := copilotFile(providers.CopilotDir(), key)
		if err != nil {
			return nil, err
		}
		b.Files["apps.json"] = data
	}
	if _, err := Check(b); err != nil {
		return nil, err
	}
	return b, nil
}

func readSmall(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() || fi.Size() > MaxFile {
		return nil, fmt.Errorf("%s is not a sign-in file", filepath.Base(path))
	}
	return os.ReadFile(path)
}

// copilotEntry is one GitHub sign-in of Copilot's editors' files.
type copilotEntry struct {
	User       string `json:"user"`
	OAuthToken string `json:"oauth_token"`
	AppID      string `json:"githubAppId,omitempty"`
}

// copilotFile is an apps.json with the GitHub sign-ins of dir (its
// apps.json, else its hosts.json, as providers.CopilotTokens reads them)
// whose login has key, and no other.
func copilotFile(dir, key string) ([]byte, error) {
	for _, name := range []string{"apps.json", "hosts.json"} {
		data, err := readSmall(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		var m map[string]copilotEntry
		if json.Unmarshal(data, &m) != nil {
			continue
		}
		out := map[string]copilotEntry{}
		for host, e := range m {
			if strings.HasPrefix(host, "github.com") && e.OAuthToken != "" && Key("copilot", strings.ToLower(e.User)) == key {
				out[host] = e
			}
		}
		if len(out) > 0 {
			return json.MarshalIndent(out, "", "  ")
		}
	}
	return nil, ErrNotFound
}

// Check is what the Hub makes sure of before it keeps a bundle: a
// program whose sign-in is copied, exactly its files, each small and of
// the program's format, signed in to the account the bundle says (its
// Key). It returns the account's name as the files give it.
func Check(b *Bundle) (account string, err error) {
	if b == nil {
		return "", errors.New("no sign-in")
	}
	names, ok := Files[b.Kind]
	if !ok {
		return "", fmt.Errorf("a %q sign-in cannot be added this way", b.Kind)
	}
	if len(b.Files) != len(names) {
		return "", fmt.Errorf("a %s sign-in is the files %s", b.Kind, strings.Join(names, ", "))
	}
	for _, n := range names {
		data, ok := b.Files[n]
		if !ok {
			return "", fmt.Errorf("a %s sign-in is the files %s", b.Kind, strings.Join(names, ", "))
		}
		if len(data) == 0 || len(data) > MaxFile {
			return "", fmt.Errorf("%s is empty or too large", n)
		}
		if !json.Valid(data) {
			return "", fmt.Errorf("%s is not JSON", n)
		}
	}
	var identity string
	switch b.Kind {
	case "codex":
		email, _, id, err := providers.CodexWho(b.Files["auth.json"])
		if err != nil {
			return "", fmt.Errorf("auth.json: %w", err)
		}
		account, identity = orID(email, id), id
	case "copilot":
		var m map[string]copilotEntry
		if err := json.Unmarshal(b.Files["apps.json"], &m); err != nil {
			return "", fmt.Errorf("apps.json: %w", err)
		}
		for host, e := range m {
			u := strings.ToLower(e.User)
			if !strings.HasPrefix(host, "github.com") || e.OAuthToken == "" || u == "" || identity != "" && u != identity {
				return "", errors.New("apps.json must hold one GitHub account's sign-in")
			}
			identity, account = u, e.User
		}
		if identity == "" {
			return "", errors.New("apps.json holds no GitHub sign-in")
		}
	}
	if Key(b.Kind, identity) != b.Key {
		return "", errors.New("the sign-in is not the account that was offered")
	}
	return account, nil
}

// Source is where a sign-in home on the Hub came from, kept in it as
// SourceFile.
type Source struct {
	Machine  string    `json:"machine"`
	Account  string    `json:"account,omitempty"`
	By       string    `json:"by,omitempty"` // who added it (the gateway's requester)
	Imported time.Time `json:"imported"`
}

// SourceFile is the small note in a sign-in home copied from a machine.
const SourceFile = "paddock-source.json"

// ReadSource is home's Source; false for a home signed in on the Hub.
func ReadSource(home string) (Source, bool) {
	var s Source
	data, err := os.ReadFile(filepath.Join(home, SourceFile))
	if err != nil || len(data) > MaxFile || json.Unmarshal(data, &s) != nil || s.Machine == "" {
		return Source{}, false
	}
	return s, true
}

// WriteHome keeps a checked bundle as a new sign-in home of the Hub,
// <paddockHome>/accounts/<kind>/<UTC time>, as a sign-in made there is
// kept (internal/signin), with src beside it.
func WriteHome(paddockHome string, b *Bundle, src Source) (string, error) {
	if _, err := Check(b); err != nil {
		return "", err
	}
	root := filepath.Join(paddockHome, "accounts", b.Kind)
	if err := os.MkdirAll(root, 0o700); err != nil {
		return "", err
	}
	name := time.Now().UTC().Format("20060102-150405")
	var dir string
	for i := 1; ; i++ {
		dir = filepath.Join(root, name)
		if i > 1 {
			dir += fmt.Sprintf("-%d", i)
		}
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			break
		}
		if !os.IsExist(err) || i > 100 {
			return "", err
		}
	}
	note, _ := json.MarshalIndent(src, "", "  ")
	files := map[string][]byte{SourceFile: note}
	for n, data := range b.Files {
		files[n] = bytes.Clone(data)
	}
	for n, data := range files {
		if err := os.WriteFile(filepath.Join(dir, n), data, 0o600); err != nil {
			os.RemoveAll(dir)
			return "", err
		}
	}
	return dir, nil
}
