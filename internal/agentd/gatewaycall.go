package agentd

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"paddock/internal/agentcfg"
	"paddock/internal/claudeauth"
	"paddock/internal/netproxy"
)

// gatewayCall sends method path to the gateway at base, never through a
// proxy, and gives up after three seconds. It reports whether the
// gateway answered 200, with out (when not nil) decoded from the reply.
func gatewayCall(ctx context.Context, method, base, path string, out any) bool {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, base+path, nil)
	if err != nil {
		return false
	}
	resp, err := netproxy.Local.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	return out == nil || json.NewDecoder(resp.Body).Decode(out) == nil
}

// gatewayDrop tells the gateway that session is over, so the Claude Code
// runs the bridge keeps for it (idle, or waiting for a tool's result that
// will not come now) give their places back at once instead of after a
// minute and only when room is short. Not waited on; a gateway that is
// away or older is no matter.
func gatewayDrop(base, session string) {
	if base == "" || session == "" {
		return
	}
	go gatewayCall(context.Background(), "POST", base, "/paddock/sessions/"+url.PathEscape(session)+"/drop", nil)
}

// poolServes asks the gateway (route/try: nothing sent, counted or kept)
// whether anything in the pool can serve model for a new session of agent
// (its name for the message). When no account can (none of that model's
// vendor in the pool, and this machine's own login kept out or not there)
// the session does not start: there is no direct way to fall back on
// (0.0.23). A gateway that can't be asked, an empty model (the program's
// own default) and accounts that are only resting go on: the turn says
// so then.
//
// A model that is not a pool ref (a 0.0.22 default or an older phone's
// "opus", "sonnet[1m]", "default", a bare Codex model) is asked as the
// full id the program would send (poolAsk); when nothing lists that bare
// id, it is asked again as the program's own vendor's ref, so only a
// vendor with no account in the pool refuses it.
//
// use is the model to start on: model, or for a Claude Code alias whose
// newest generation no account has, the newest one the pool does have
// ("opus" where the plan stops at Opus 5.5).
func poolServes(ctx context.Context, base, agent, name, model string) (use string, err error) {
	if base == "" || model == "" {
		return model, nil
	}
	asks := poolAsk(agent, model)
	ask := asks[0]
	n := tryRoute(ctx, base, agent, ask)
	for _, older := range asks[1:] {
		if !strings.HasPrefix(n, "nothing in the pool serves") {
			break
		}
		if tryRoute(ctx, base, agent, older) == "" {
			return "claude/" + older, nil
		}
	}
	if v := agentcfg.Vendor(agent); strings.HasPrefix(n, "nothing in the pool serves") && !agentcfg.PoolRef(agent, ask) && v != "" {
		n = tryRoute(ctx, base, agent, v+"/"+ask)
	}
	// the gateway's words: nothing resolves the model; no account at all
	// (gateway.NoAccount); the own login kept out (gateway.OwnLoginOut)
	if !strings.HasPrefix(n, "nothing in the pool serves") && !strings.HasPrefix(n, "No account in the pool") && !strings.Contains(n, "own login for it is kept out") {
		return model, nil
	}
	return "", badRequest(fmt.Errorf("%s can't start on %s: no account in the quota pool serves it. Add an account on the Quotas page, or put this machine's own login in the pool there", name, model))
}

// tryRoute is the gateway's route/try "nothing" for model: "" when
// something serves it or the gateway can't be asked.
func tryRoute(ctx context.Context, base, agent, model string) string {
	body, _ := json.Marshal(map[string]string{"model": model, "shape": "short", "harness": agent})
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/paddock/route/try", bytes.NewReader(body))
	if err != nil {
		return ""
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := netproxy.Local.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var res struct {
		Nothing string `json:"nothing"`
	}
	if resp.StatusCode != http.StatusOK || json.NewDecoder(resp.Body).Decode(&res) != nil {
		return ""
	}
	return res.Nothing
}

// poolAsk is model as the gateway will see it from program: a pool ref
// as it is; a bare model without Claude Code's "[1m]", and Claude Code's
// aliases (opus, sonnet, haiku, fable, default, opusplan) as the full id
// it sends for them (claudeauth.DefaultModels of that kind), the newest
// first.
func poolAsk(program, model string) []string {
	if agentcfg.PoolRef(program, model) {
		return []string{model}
	}
	m := strings.TrimSuffix(model, "[1m]")
	if agentcfg.Vendor(program) != "claude" {
		return []string{m}
	}
	kind := strings.ToLower(m)
	switch kind {
	case "default", "best", "opusplan":
		kind = "opus"
	case "opus", "sonnet", "haiku", "fable":
	default:
		return []string{m}
	}
	var ids []string
	for _, id := range claudeauth.DefaultModels {
		if strings.HasPrefix(id, "claude-"+kind+"-") {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return []string{m}
	}
	return ids
}
