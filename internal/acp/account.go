package acp

import (
	"encoding/json"
	"errors"
	"strings"
)

// Claude Code (2.1.333 on) records in a conversation the account and
// organization it began under, and will not send a turn of it from
// another sign-in: "This session belongs to another account, so nothing
// was sent." in its own interface (which asks which account to use), and
// "Nothing was sent: this session can't continue on your current
// sign-in…" and its kin where it cannot ask. Nothing reaches the model:
// the prompt is still the user's to send.

// ErrorKindAccount is the kind (RPCError data {"paddock": {"kind": …}})
// of a prompt Claude Code refused because the conversation began on
// another sign-in than the current one.
const ErrorKindAccount = "account_mismatch"

// accountRefusals are the parts of Claude Code's refusals that say so.
var accountRefusals = []string{
	"belongs to another account",
	"can't continue on your current sign-in",
	"can’t continue on your current sign-in",
	"sign-in was replaced by one for a different or unknown organization",
	"organization of this session's sign-in wasn't known",
	"would replace its sign-in",
}

// AccountRefusal reports whether text is Claude Code refusing a turn of a
// conversation begun on another sign-in.
func AccountRefusal(text string) bool {
	if !strings.Contains(strings.ToLower(text), "sent") && !strings.Contains(text, "belongs to another account") {
		return false
	}
	for _, r := range accountRefusals {
		if strings.Contains(text, r) {
			return true
		}
	}
	return false
}

// AccountError is the error a driver gives for such a refusal: the
// refusal's own words, of kind ErrorKindAccount.
func AccountError(msg string) *RPCError {
	data, _ := json.Marshal(map[string]any{"paddock": map[string]string{"kind": ErrorKindAccount}})
	return &RPCError{Code: CodeInternal, Message: msg, Data: data}
}

// ErrorKind is the kind Paddock gave err (RPCError data
// {"paddock": {"kind": …}}), or ErrorKindAccount for an adapter's error
// that carries Claude Code's refusal in its words; "" for others.
func ErrorKind(err error) string {
	var re *RPCError
	if errors.As(err, &re) && len(re.Data) > 0 {
		var d struct {
			Paddock struct {
				Kind string `json:"kind"`
			} `json:"paddock"`
		}
		if json.Unmarshal(re.Data, &d) == nil && d.Paddock.Kind != "" {
			return d.Paddock.Kind
		}
	}
	if err != nil && AccountRefusal(err.Error()) {
		return ErrorKindAccount
	}
	return ""
}
