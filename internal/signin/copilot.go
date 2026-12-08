package signin

// GitHub Copilot: GitHub's device flow, with the OAuth app Copilot's
// editors sign in with. The user types the code at github.com/login/device;
// the token GitHub then gives is kept as an editor's apps.json in the new
// home, which the Copilot provider reads.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"paddock/internal/providers"
)

// copilotClientID is the OAuth app of Copilot's editors.
const copilotClientID = "Iv1.b507a08c87ecfe98"

// GitHub's device flow; vars so tests can point them elsewhere.
var (
	GitHubDeviceURL = "https://github.com/login/device/code"
	GitHubTokenURL  = "https://github.com/login/oauth/access_token"
	GitHubUserURL   = "https://api.github.com/user"
	GitHubDevice    = "https://github.com/login/device"
	// PollFloor is the least wait between polls, whatever GitHub says.
	PollFloor = time.Second
)

func gitHub(ctx context.Context, method, u string, form url.Values, bearer string, v any) error {
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if bearer != "" {
		req.Header.Set("Authorization", "token "+bearer)
	}
	req.Header.Set("Accept", "application/json")
	res, err := providers.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if res.StatusCode != http.StatusOK {
		return errors.New("GitHub: " + apiError(b, res.Status))
	}
	return json.Unmarshal(b, v)
}

func (f *flow) beginCopilot() error {
	ctx, cancel := context.WithCancel(context.Background())
	var dc struct {
		DeviceCode string `json:"device_code"`
		UserCode   string `json:"user_code"`
		URI        string `json:"verification_uri"`
		Interval   int    `json:"interval"`
	}
	sctx, scancel := context.WithTimeout(ctx, 30*time.Second)
	defer scancel()
	if err := gitHub(sctx, http.MethodPost, GitHubDeviceURL, url.Values{"client_id": {copilotClientID}, "scope": {"read:user"}}, "", &dc); err != nil {
		cancel()
		return err
	}
	if dc.DeviceCode == "" || dc.UserCode == "" {
		cancel()
		return errors.New("GitHub gave no device code")
	}
	f.st.URL, f.st.Code = dc.URI, dc.UserCode
	if f.st.URL == "" {
		f.st.URL = GitHubDevice
	}
	f.stop = cancel
	interval := max(time.Duration(dc.Interval)*time.Second, PollFloor)
	go f.pollCopilot(ctx, dc.DeviceCode, interval)
	return nil
}

func (f *flow) pollCopilot(ctx context.Context, device string, interval time.Duration) {
	fail := func(msg string) { f.finish(State{State: "failed", Message: msg}) }
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(interval):
		}
		var tok struct {
			Token string `json:"access_token"`
			Error string `json:"error"`
			Desc  string `json:"error_description"`
		}
		err := gitHub(ctx, http.MethodPost, GitHubTokenURL, url.Values{"client_id": {copilotClientID}, "device_code": {device},
			"grant_type": {"urn:ietf:params:oauth:grant-type:device_code"}}, "", &tok)
		switch {
		case ctx.Err() != nil:
			return
		case err != nil:
			// a hiccup: ask again, unless it keeps failing
			if misses++; misses >= 5 {
				fail("Couldn't get the token from GitHub: " + err.Error())
				return
			}
			log.Printf("copilot sign-in: asking GitHub for the token failed: %v", err)
			continue
		}
		misses = 0
		switch tok.Error {
		case "authorization_pending":
			continue
		case "slow_down":
			interval += 5 * time.Second
			continue
		case "expired_token":
			fail("The code expired. Start again.")
			return
		case "access_denied":
			fail("The sign-in was declined on GitHub.")
			return
		}
		if tok.Error != "" || tok.Token == "" {
			fail("GitHub: " + strings.TrimSpace(tok.Error+" "+tok.Desc))
			return
		}
		var who struct {
			Login string `json:"login"`
		}
		uctx, cancel := context.WithTimeout(ctx, time.Minute)
		err = gitHub(uctx, http.MethodGet, GitHubUserURL, nil, tok.Token, &who)
		cancel()
		if ctx.Err() != nil {
			return
		}
		if err != nil || who.Login == "" {
			msg := "GitHub didn't say whose account this is"
			if err != nil {
				msg += ": " + err.Error()
			}
			fail(msg)
			return
		}
		file, _ := json.MarshalIndent(map[string]any{
			"github.com:" + copilotClientID: map[string]string{"user": who.Login, "oauth_token": tok.Token, "githubAppId": copilotClientID},
		}, "", "  ")
		if err := f.keep(func() error { return os.WriteFile(filepath.Join(f.home, "apps.json"), file, 0o600) }); err != nil {
			return
		}
		f.signedIn(who.Login)
		return
	}
}
