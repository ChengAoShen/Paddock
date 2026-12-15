package claudebridge

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"paddock/internal/proc"
)

// Warm sends dir's account one tiny turn on its cheapest model, which
// starts its 5-hour window (magpie's claude_warmup.go).
func (b *Bridge) Warm(ctx context.Context, dir string) error {
	bin, err := b.binary()
	if err != nil {
		return err
	}
	tmp, err := tempDir("warm-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	cmd := proc.Hide(exec.CommandContext(ctx, bin, "-p", "--output-format", "json", "--model", "haiku",
		"--tools", "", "--strict-mcp-config", "--setting-sources", "", "--settings", `{"disableDeepLinkRegistration":"disable"}`,
		"--no-session-persistence"))
	cmd.Dir = tmp
	cmd.Env = cleanEnv(os.Environ(), b.opt.Env, dir)
	cmd.Stdin = strings.NewReader("hi")
	out, err := cmd.Output()
	var res struct {
		IsError bool   `json:"is_error"`
		Result  string `json:"result"`
	}
	if jerr := json.Unmarshal(bytes.TrimSpace(out), &res); jerr == nil && res.IsError {
		return fmt.Errorf("claude: %s", res.Result)
	}
	if err != nil {
		return fmt.Errorf("claude: %w", err)
	}
	return nil
}
