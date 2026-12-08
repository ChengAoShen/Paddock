package signin

// ChatGPT (Codex): the browser sign-in `codex login` runs, with its OAuth
// client. ChatGPT sends the browser back only to port 1455; when that
// port can't be had, the address the browser ends on, pasted, finishes it.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/providers"
)

// ChatGPT's sign-in; vars so tests can point them elsewhere.
var (
	CodexAuthorizeURL = "https://auth.openai.com/oauth/authorize"
	CodexTokenURL     = "https://auth.openai.com/oauth/token"
	CodexCallbackAddr = "127.0.0.1:1455"
)

const codexScopes = "openid profile email offline_access api.connectors.read api.connectors.invoke"

func (f *flow) beginCodex() error {
	sum := sha256.Sum256([]byte(f.verifier))
	_, port, _ := net.SplitHostPort(CodexCallbackAddr)
	f.redirect = "http://localhost:" + port + "/auth/callback"
	q := url.Values{}
	q.Set("response_type", "code")
	q.Set("client_id", providers.CodexClientID)
	q.Set("redirect_uri", f.redirect)
	q.Set("scope", codexScopes)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(sum[:]))
	q.Set("code_challenge_method", "S256")
	q.Set("id_token_add_organizations", "true")
	q.Set("codex_cli_simplified_flow", "true")
	q.Set("state", f.state)
	q.Set("originator", "codex_cli_rs")
	f.st.URL = CodexAuthorizeURL + "?" + q.Encode()
	f.st.Paste = true

	mux := http.NewServeMux()
	mux.HandleFunc("/auth/callback", f.codexCallback)
	mux.HandleFunc("/cancel", func(w http.ResponseWriter, _ *http.Request) {
		// another `codex login` wants the port, as Codex itself asks
		f.finish(State{State: "canceled"})
		w.WriteHeader(http.StatusNoContent)
	})
	f.srv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	// a port that can't be had leaves the pasted address
	if ln, err := listenCodex(); err == nil {
		go func() { _ = f.srv.Serve(ln) }()
	}
	return nil
}

// listenCodex takes Codex's callback port; a `codex login` waiting there
// is asked to stop first, as Codex itself does.
func listenCodex() (net.Listener, error) {
	var err error
	for i := 0; i < 10; i++ {
		var ln net.Listener
		if ln, err = net.Listen("tcp", CodexCallbackAddr); err == nil {
			return ln, nil
		}
		if i == 0 {
			c := http.Client{Timeout: 2 * time.Second}
			if res, err := c.Get("http://" + CodexCallbackAddr + "/cancel"); err == nil {
				res.Body.Close()
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	return nil, err
}

func (f *flow) codexCallback(w http.ResponseWriter, r *http.Request) {
	if err := f.codexDone(r.Context(), r.URL.Query()); err != nil {
		page(w, false, "Sign-in didn't finish", err.Error())
		return
	}
	page(w, true, "You're signed in", "You can close this tab and go back to Paddock.")
}

// pasteCodex takes the address the browser was sent back to.
func (f *flow) pasteCodex(text string) error {
	u, err := url.Parse(text)
	if err != nil || u.RawQuery == "" {
		return errors.New("paste the whole address the browser ended on")
	}
	want, _ := url.Parse(f.redirect)
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
	default:
		return errors.New("that address isn't from this sign-in")
	}
	if u.Path != want.Path {
		return errors.New("that address isn't from this sign-in")
	}
	return f.codexDone(context.Background(), u.Query())
}

// codexDone trades the code the browser came back with for the tokens,
// once, and keeps them as Codex's auth.json.
func (f *flow) codexDone(ctx context.Context, q url.Values) error {
	if e := q.Get("error"); e != "" {
		msg := q.Get("error_description")
		if msg == "" {
			msg = e
		}
		f.finish(State{State: "failed", Message: msg})
		return errors.New(msg)
	}
	if q.Get("state") != f.state || q.Get("code") == "" {
		return errors.New("that isn't from this sign-in; start it again")
	}
	f.mu.Lock()
	if f.claimed || f.finished {
		f.mu.Unlock()
		return errors.New("this sign-in is already finishing")
	}
	f.claimed = true
	f.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	email, err := f.codexExchange(ctx, q.Get("code"))
	if err != nil {
		f.finish(State{State: "failed", Message: err.Error()})
		return err
	}
	f.signedIn(email)
	return nil
}

func (f *flow) codexExchange(ctx context.Context, code string) (string, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {f.redirect},
		"client_id": {providers.CodexClientID}, "code_verifier": {f.verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, CodexTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	providers.CodexClientHeaders(req.Header)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	res, err := providers.HTTPClient.Do(req)
	if err != nil {
		return "", err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ChatGPT refused the sign-in (%d): %s", res.StatusCode, apiError(b, res.Status))
	}
	var tok struct {
		IDToken      string `json:"id_token"`
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
	}
	if err := json.Unmarshal(b, &tok); err != nil || tok.AccessToken == "" || tok.RefreshToken == "" || tok.IDToken == "" {
		return "", errors.New("ChatGPT sent back no token")
	}
	auth, _ := jwtClaims(tok.IDToken)["https://api.openai.com/auth"].(map[string]any)
	account, _ := auth["chatgpt_account_id"].(string)
	file, err := json.MarshalIndent(map[string]any{
		"OPENAI_API_KEY": nil,
		"auth_mode":      "chatgpt",
		"tokens": map[string]string{"id_token": tok.IDToken, "access_token": tok.AccessToken,
			"refresh_token": tok.RefreshToken, "account_id": account},
		"last_refresh": time.Now().UTC().Format(time.RFC3339Nano),
	}, "", "  ")
	if err != nil {
		return "", err
	}
	if err := f.keep(func() error { return os.WriteFile(filepath.Join(f.home, "auth.json"), file, 0o600) }); err != nil {
		return "", err
	}
	email, _, err := providers.CodexSignIn(f.home)
	if err != nil {
		return "", errors.New("ChatGPT signed in, but its sign-in can't be read: " + err.Error())
	}
	return email, nil
}

func jwtClaims(tok string) map[string]any {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(parts[1], "="))
	if err != nil {
		return nil
	}
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	return m
}

// apiError is the message in a vendor's error body, else status.
func apiError(b []byte, status string) string {
	var e struct {
		Error            any    `json:"error"`
		ErrorDescription string `json:"error_description"`
		Message          string `json:"message"`
	}
	_ = json.Unmarshal(b, &e)
	switch {
	case e.ErrorDescription != "":
		return e.ErrorDescription
	case e.Message != "":
		return e.Message
	}
	if m, ok := e.Error.(map[string]any); ok {
		if s, _ := m["message"].(string); s != "" {
			return s
		}
	}
	if s, ok := e.Error.(string); ok && s != "" {
		return s
	}
	return status
}
