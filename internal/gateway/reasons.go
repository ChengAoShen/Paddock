package gateway

import (
	"fmt"
	"strings"
)

// Reasons as codes. The routing log says why a request went where it
// went in English words (RouteEntry.Reason, TierReason, Decision,
// TierFallback); beside each it sends the same as codes with their
// parameters (ReasonCodes, TierCodes, DecisionCode, TierFallbackCode), so
// a client says it in its own language. The words stay for older clients.

// Code is a reason's code and its parameters.
type Code struct {
	Code string   `json:"code"`
	Args []string `json:"args,omitempty"`
}

func code(c string, args ...string) Code { return Code{Code: c, Args: args} }

func (c Code) arg(i int) string {
	if i < len(c.Args) {
		return c.Args[i]
	}
	return ""
}

// The difficulty signals (TierCodes).
const (
	SigBackgroundModel = "background_model" // model
	SigBackground      = "background"       // the agent's housekeeping prompt it matched
	SigEffort          = "effort"           // level
	SigContext         = "context"          // thousands of tokens
	SigLongPrompt      = "long_prompt"      // thousands of tokens, or none
	SigVeryShortPrompt = "very_short_prompt"
	SigShortPrompt     = "short_prompt"
	SigLongCode        = "long_code"
	SigImages          = "images"
	SigNoTools         = "no_tools"
	SigTurns           = "turns"          // messages
	SigHeavyWords      = "heavy_words"    // the words
	SigLightWord       = "light_word"     // the word
	SigStickySession   = "sticky_session" // locked to turn-1 model for prompt cache
	SigAgentFloor      = "agent_floor"    // an agent's turn (it has tools) starts at standard
	SigNone            = "no_signal"
)

// signalText is a difficulty signal in English.
func signalText(c Code) string {
	a := c.arg(0)
	switch c.Code {
	case SigBackgroundModel:
		return "background model " + a
	case SigBackground:
		return "background request (" + a + ")"
	case SigEffort:
		return "effort " + a
	case SigContext:
		return a + "k-token context"
	case SigLongPrompt:
		if a != "" {
			return "long prompt (~" + a + "k tokens)"
		}
		return "long prompt"
	case SigVeryShortPrompt:
		return "very short prompt"
	case SigShortPrompt:
		return "short prompt"
	case SigLongCode:
		return "long code block"
	case SigImages:
		return "images"
	case SigNoTools:
		return "no tools"
	case SigTurns:
		return a + " turns deep"
	case SigHeavyWords:
		return `"` + strings.Join(c.Args, `", "`) + `"`
	case SigLightWord:
		return `"` + a + `"`
	case SigStickySession:
		return "session sticky (prompt cache)"
	case SigAgentFloor:
		return "an agent's turn starts at standard"
	case SigNone:
		return "no strong signal"
	}
	return c.Code
}

func signalsText(cs []Code) string {
	var ws []string
	for _, c := range cs {
		ws = append(ws, signalText(c))
	}
	return strings.Join(ws, ", ")
}

// Why a request went to its account (ReasonCodes; the first is the
// reason, a later one adds to it).
const (
	ReasonFailover      = "failover"       // earlier tries that failed
	ReasonSticky        = "sticky"         // the session's account, its prompt cache
	ReasonFirstBy       = "first_by"       // strategy
	ReasonOthersResting = "others_resting" // the accounts before it resting or lacking the model
	ReasonWaited        = "waited"         // how long it waited for a Claude Code process (a Go duration)
	ReasonModelGone     = "model_gone"     // provider, model: the vendor no longer has it
	ReasonNoProvider    = "no_provider"    // model nothing serves
)

// reasonText is a route reason in English.
func reasonText(c Code) string {
	switch c.Code {
	case ReasonFailover:
		return "failover: " + c.arg(0) + " earlier tries failed"
	case ReasonSticky:
		return "session sticky (prompt cache)"
	case ReasonFirstBy:
		return "first by " + c.arg(0)
	case ReasonOthersResting:
		return "earlier accounts resting or lacking the model"
	case ReasonWaited:
		return "waited " + c.arg(0) + " for a Claude Code process"
	case ReasonModelGone:
		return c.arg(0) + " no longer has " + c.arg(1) + ": left out of its models, the request goes on to the next"
	case ReasonNoProvider:
		return fmt.Sprintf("no provider serves model %q", c.arg(0))
	}
	return c.Code
}

func reasonsText(cs []Code) string {
	var ws []string
	for _, c := range cs {
		ws = append(ws, reasonText(c))
	}
	return strings.Join(ws, "; ")
}

// DecisionCode is a Decision as codes: the request's tier and its
// signals are the entry's (Tier, TierCodes); Group is the automatic group
// it was routed as, Model and Account where it went, Why why that
// account (DecFailedBefore, DecSticky, DecStrategy with the strategy,
// DecOthersResting, or DecPassed with the stronger model passed over).
type DecisionCode struct {
	Group   string `json:"group"`
	Model   string `json:"model"`
	Account string `json:"account,omitempty"`
	Why     Code   `json:"why"`
}

// Why an automatic group's request went to its account.
const (
	DecFailedBefore  = "failed_before"
	DecSticky        = "sticky"
	DecStrategy      = "strategy" // strategy
	DecOthersResting = "others_resting"
	DecPassed        = "passed" // the model passed over
)

// TierFallbackCode codes (args: the tier, its ref, then where it went:
// "tier" or "auto", that tier, its ref).
const (
	FallEmpty   = "tier_empty"   // the tier serves no model
	FallResting = "tier_resting" // every account of the tier is resting or used up
	FallNone    = "tier_none"    // no tier nor automatic group serves a model
)
