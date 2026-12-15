package providers

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Saved accounts of the programs that keep their sign-in in a home folder
// a variable names (COPILOT_HOME, KIMI_CODE_HOME…): one folder per
// account, as for Claude Code's CLAUDE_CONFIG_DIR and Codex's CODEX_HOME.
// Paddock makes the folder under <Paddock home>/accounts/<kind>/, the
// person signs in there with the program's own login command (in a
// terminal: signin), and a direct conversation of the program then runs
// with the variable set to the account's folder.
//
// The variables, folders and login commands follow Orca
// (src/main/acp/launch/acp-account-binding.ts and each program's launch
// spec; agent-session-setup-commands.ts for the logins), checked
// 2026-12. Which conversation folders are shared between homes, and why
// a running conversation is not moved to another account, is in
// docs/AGENTS.md ("各程序的账号").

// ProgramHome is one program's way of keeping its sign-in in a home.
type ProgramHome struct {
	// Program is the program's id (agentcfg); Kind the kind of its
	// accounts: the folder under accounts/, and the gateway provider that
	// lists them (HomeProvider), "home-<program>" so it is never taken for
	// a pool provider's kind (a Kimi API key is kind "kimi").
	Program string
	Kind    string
	Name    string
	// Var is the variable that names the home; WinVar the one on Windows
	// when another (APPDATA for XDG_DATA_HOME).
	Var    string
	WinVar string
	// Default is the person's own home when Var is unset, from their home
	// folder ("" when the program has no single one: Goose).
	Default func(userHome string) string
	// Dir is the program's own folder inside the home: "" the home itself,
	// else a folder in it (Gemini's .gemini, Droid's .factory, Kilo's
	// kilo under XDG_DATA_HOME).
	Dir string
	// SignedIn are files in Dir that exist once the program is signed in;
	// none: any file in Dir the program wrote counts.
	SignedIn []string
	// Who reads who Dir is signed in as (an email, a login), "" unknown.
	// WhoSigns: Dir is signed in only when Who names someone (Copilot CLI
	// writes its config.json before any sign-in).
	Who      func(dir string) string
	WhoSigns bool
	// History are the folders in Dir that keep its conversations, each a
	// plain folder apart from the sign-in: linked to the own home's, so a
	// conversation shows under every account (ShareHistory).
	History []string
	// Login is the program's own login command, run with Var set to the
	// new home; Slash is what to type in it when Login opens the
	// program's own interface ("/login").
	Login []string
	Slash string
	// Pool: the gateway's own provider of this kind keeps these homes
	// (Grok Build's GrokProvider), so no HomeProvider is made for it.
	Pool bool
}

func home(elem ...string) func(string) string {
	return func(h string) string { return filepath.Join(append([]string{h}, elem...)...) }
}

func root(h string) string { return h }

// dataHome is XDG_DATA_HOME's default: ~/.local/share, or on Windows
// %APPDATA% (the Node programs that read it fall back there).
func dataHome(h string) string {
	if runtime.GOOS == "windows" {
		if v := os.Getenv("APPDATA"); v != "" {
			return v
		}
		return filepath.Join(h, "AppData", "Roaming")
	}
	return filepath.Join(h, ".local", "share")
}

// ProgramHomes is the table, one row a program.
var ProgramHomes = []ProgramHome{
	{Program: "copilot", Kind: "home-copilot", Name: "GitHub Copilot CLI", Var: "COPILOT_HOME", Default: home(".copilot"),
		Who: copilotWho, WhoSigns: true, History: []string{"session-state"}, Login: []string{"copilot", "login"}},
	{Program: "kimi", Kind: "home-kimi", Name: "Kimi Code", Var: "KIMI_CODE_HOME", Default: home(".kimi-code"),
		SignedIn: []string{"credentials"}, History: []string{"sessions"}, Login: []string{"kimi", "login"}},
	{Program: "gemini", Kind: "home-gemini", Name: "Gemini CLI", Var: "GEMINI_CLI_HOME", Default: root, Dir: ".gemini",
		SignedIn: []string{"oauth_creds.json"}, Who: geminiWho, Login: []string{"gemini"}, Slash: "/auth"},
	{Program: "cursor", Kind: "home-cursor", Name: "Cursor CLI", Var: "CURSOR_CONFIG_DIR", Default: home(".cursor"),
		SignedIn: []string{"cli-config.json"}, Who: cursorWho, Login: []string{"cursor-agent", "login"}},
	{Program: "droid", Kind: "home-droid", Name: "Factory Droid", Var: "FACTORY_HOME_OVERRIDE", Default: root, Dir: ".factory",
		History: []string{"sessions"}, Login: []string{"droid"}, Slash: "/login"},
	{Program: "qodercn", Kind: "home-qodercn", Name: "Qoder CLI (China)", Var: "QODERCN_CONFIG_DIR", Default: home(".qoder-cn"),
		Login: []string{"qoderclicn"}, Slash: "/login"},
	{Program: "grok", Kind: "grok", Name: "Grok Build", Var: "GROK_HOME", Default: home(".grok"),
		SignedIn: []string{"auth.json"}, Login: []string{"grok", "login"}, Pool: true},
	{Program: "pi", Kind: "home-pi", Name: "Pi", Var: "PI_CODING_AGENT_DIR", Default: home(".pi", "agent"),
		SignedIn: []string{"auth.json"}, History: []string{"sessions"}, Login: []string{"pi"}, Slash: "/login"},
	{Program: "omp", Kind: "home-omp", Name: "Oh My Pi", Var: "PI_CODING_AGENT_DIR", Default: home(".omp", "agent"),
		SignedIn: []string{"auth.json"}, History: []string{"sessions"}, Login: []string{"omp"}, Slash: "/login"},
	{Program: "kiro", Kind: "home-kiro", Name: "Kiro CLI", Var: "KIRO_HOME", Default: home(".kiro"),
		Login: []string{"kiro-cli", "login"}},
	{Program: "qwen", Kind: "home-qwen", Name: "Qwen Code", Var: "QWEN_HOME", Default: home(".qwen"),
		SignedIn: []string{"oauth_creds.json"}, Login: []string{"qwen"}, Slash: "/auth"},
	{Program: "cline", Kind: "home-cline", Name: "Cline CLI", Var: "CLINE_DIR", Default: home(".cline"),
		Login: []string{"cline", "auth"}},
	{Program: "dsh", Kind: "home-dsh", Name: "DeepSeek Harness", Var: "DSH_HOME", Default: home(".dsh"),
		History: []string{"sessions"}, Login: []string{"dsh", "web"}},
	{Program: "auggie", Kind: "home-auggie", Name: "Auggie (Augment)", Var: "AUGMENT_CACHE_DIR", Default: home(".augment"),
		Login: []string{"auggie", "auth", "login", "--headless"}},
	{Program: "hermes", Kind: "home-hermes", Name: "Hermes Agent", Var: "HERMES_HOME", Default: home(".hermes"),
		Login: []string{"hermes", "model"}},
	{Program: "goose", Kind: "home-goose", Name: "Goose", Var: "GOOSE_PATH_ROOT",
		Login: []string{"goose", "configure"}},
	{Program: "codebuddy", Kind: "home-codebuddy", Name: "CodeBuddy Code", Var: "CODEBUDDY_CONFIG_DIR", Default: home(".codebuddy"),
		Login: []string{"codebuddy"}, Slash: "/login"},
	{Program: "kilo", Kind: "home-kilo", Name: "Kilo", Var: "XDG_DATA_HOME", WinVar: "APPDATA", Default: dataHome, Dir: "kilo",
		Login: []string{"kilo", "auth", "login"}},
	{Program: "mimo", Kind: "home-mimo", Name: "MiMo Code", Var: "XDG_DATA_HOME", WinVar: "APPDATA", Default: dataHome, Dir: "mimocode",
		Login: []string{"mimo", "auth", "login"}},
	{Program: "devin", Kind: "home-devin", Name: "Devin", Var: "XDG_DATA_HOME", WinVar: "APPDATA", Default: dataHome, Dir: "devin",
		SignedIn: []string{"credentials.toml"}, Login: []string{"devin", "auth", "login"}},
}

// ProgramHomeOf is program's row (by its id), or nil.
func ProgramHomeOf(program string) *ProgramHome {
	for i := range ProgramHomes {
		if ProgramHomes[i].Program == program {
			return &ProgramHomes[i]
		}
	}
	return nil
}

// ProgramHomeKind is the row of the accounts kind ("home-kimi"), or nil.
func ProgramHomeKind(kind string) *ProgramHome {
	for i := range ProgramHomes {
		if ProgramHomes[i].Kind == kind {
			return &ProgramHomes[i]
		}
	}
	return nil
}

// HomeKinds are the kinds of the programs' accounts, in the table's order.
func HomeKinds() []string {
	out := make([]string, 0, len(ProgramHomes))
	for _, h := range ProgramHomes {
		out = append(out, h.Kind)
	}
	return out
}

// Variable is the variable that names the home on this OS.
func (h *ProgramHome) Variable() string {
	if runtime.GOOS == "windows" && h.WinVar != "" {
		return h.WinVar
	}
	return h.Var
}

// Own is the person's own home on this machine: the variable when it is
// set, else the program's default ("" when it has none).
func (h *ProgramHome) Own() string {
	if v := os.Getenv(h.Variable()); v != "" {
		return v
	}
	if h.Default == nil {
		return ""
	}
	u, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return h.Default(u)
}

// Folder is the program's own folder in home.
func (h *ProgramHome) Folder(home string) string {
	if h.Dir == "" {
		return home
	}
	return filepath.Join(home, h.Dir)
}

// Signed reports whether home holds a sign-in of the program, and who.
func (h *ProgramHome) Signed(home string) (who string, ok bool) {
	if home == "" {
		return "", false
	}
	dir := h.Folder(home)
	if h.WhoSigns && h.Who != nil {
		who = h.Who(dir)
		return who, who != ""
	}
	if len(h.SignedIn) > 0 {
		for _, f := range h.SignedIn {
			if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
				ok = true
			}
		}
	} else {
		ok = wroteAny(dir, h.History)
	}
	if ok && h.Who != nil {
		who = h.Who(dir)
	}
	return who, ok
}

// wroteAny: dir holds something the program wrote: not only the links
// to the shared conversation folders, nor what Paddock set aside.
func wroteAny(dir string, shared []string) bool {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range ents {
		n := e.Name()
		if strings.HasSuffix(n, asideSuffix) || strings.HasPrefix(n, ".paddock") {
			continue
		}
		linked := false
		for _, s := range shared {
			linked = linked || n == s
		}
		if !linked {
			return true
		}
	}
	return false
}

// ShareProgramHistory links home's conversation folders to own's
// (ShareHistory for a program of the table).
func (h *ProgramHome) ShareHistory(home, own string) error {
	if home == "" || own == "" || samePath(home, own) || len(h.History) == 0 {
		return nil
	}
	dir, mine := h.Folder(home), h.Folder(own)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	var errs []error
	for _, name := range h.History {
		if err := shareDir(filepath.Join(dir, name), filepath.Join(mine, name), true); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

func readJSON(path string, v any) bool {
	b, err := os.ReadFile(path)
	return err == nil && json.Unmarshal(b, v) == nil
}

// copilotWho is the GitHub login Copilot CLI's config.json names (no
// token is read: it keeps that in the system keychain).
func copilotWho(dir string) string {
	var c struct {
		Last  *struct{ Login string }  `json:"lastLoggedInUser"`
		Users []struct{ Login string } `json:"loggedInUsers"`
		Old   []struct{ Login string } `json:"logged_in_users"`
	}
	if !readJSON(filepath.Join(dir, "config.json"), &c) {
		return ""
	}
	switch {
	case c.Last != nil && c.Last.Login != "":
		return c.Last.Login
	case len(c.Users) > 0:
		return c.Users[0].Login
	case len(c.Old) > 0:
		return c.Old[0].Login
	}
	return ""
}

// geminiWho is the active Google account of google_accounts.json.
func geminiWho(dir string) string {
	var a struct {
		Active string `json:"active"`
	}
	readJSON(filepath.Join(dir, "google_accounts.json"), &a)
	return a.Active
}

// cursorWho is the email of cli-config.json's authInfo.
func cursorWho(dir string) string {
	var c struct {
		Auth struct {
			Email string `json:"email"`
		} `json:"authInfo"`
	}
	readJSON(filepath.Join(dir, "cli-config.json"), &c)
	return c.Auth.Email
}
