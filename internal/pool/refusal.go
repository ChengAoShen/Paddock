package pool

import (
	"net/http"
	"regexp"
	"strings"
)

// Readings of a refusal beyond its kind, after magpie's gateway (routing.go,
// fallback.go).

var (
	// demandWords: the vendor too busy for anyone just now (magpie's
	// demandWords).
	demandWords = regexp.MustCompile(`(?i)high demand|(?:heavy|high|unusually high|increased) (?:load|traffic|volume)|experiencing (?:high|heavy|unusually high|increased) (?:demand|load|traffic|volume)|(?:at|over) capacity|capacity (?:issues?|constraints?)|(?:servers?|service|system|model) (?:is |are )?(?:currently |temporarily )?(?:busy|overloaded)|\boverloaded\b|try again shortly|服务器?(?:繁忙|忙碌)|系统繁忙|负载(?:过高|较高|已满)|访问(?:量|人数)?过(?:多|大)`)
	// spentWords: an allowance or a balance used up, which a moment does
	// not mend, busy words beside them or not (magpie's spentSaidWords,
	// brokeWords).
	spentWords = regexp.MustCompile(`(?i)quota|usage.?limit|limit.?reached|(?:hit|reached) your .*limit|limit.{0,24}resets|out of budget|insufficient|credit|balance|额度|用量|套餐|限额|使用上限|余额|充值`)
	// creditSoonWords: an out-of-credit refusal that says it can pass
	// soon, or that a smaller request would (magpie's creditSoon).
	creditSoonWords = regexp.MustCompile(`(?i)openrouter_in_flight_budget|can only afford|fewer max_tokens|(?:try again|retry)(?: after| in)?\s*\d|\d+\s*(?:秒|分钟|小时)[后後]`)
	// streamCreditWords: credit words in a stream's error (magpie's
	// creditWords, as streamStatus reads them).
	streamCreditWords = regexp.MustCompile(`(?i)insufficient.?(balance|credit|fund)|insufficient_quota|credit balance|billing|payment|余额|欠费|充值`)
	streamQuotaWords  = regexp.MustCompile(`(?i)quota|usage.?limit|limit.?reached|resource.?exhausted|usage_not_included`)
)

// Overloaded says a refusal is the vendor's servers too busy for the
// request: a 529 (Anthropic's overloaded_error, the ChatGPT backend's
// server_is_overloaded), a 5xx that says "overloaded", or busy words
// under any status but a sign-in's or a payment's that name no spent
// allowance (magpie's vendorOverloaded). Any account of it would have
// met the same: the model rests on the account, the account does not.
func Overloaded(status int, body []byte) bool {
	if status == 529 || status >= 500 && strings.Contains(strings.ToLower(string(body)), "overloaded") {
		return true
	}
	if status < 400 || status == http.StatusUnauthorized || status == http.StatusPaymentRequired {
		return false
	}
	return demandWords.Match(body) && !spentWords.Match(body)
}

// CreditSoon says an out-of-credit refusal names a time to try again (a
// Retry-After) or says it passes soon: it rests the first rung of the
// credit ladder and does not climb it (magpie's creditBackoff).
func CreditSoon(h http.Header, body []byte) bool {
	if h != nil && (h.Get("Retry-After") != "" || h.Get("Retry-After-Ms") != "") {
		return true
	}
	return creditSoonWords.Match(body)
}

// StreamStatus is the status an error inside a stream stands for, as the
// vendor would have answered it before streaming (magpie's streamStatus):
// a conversation past the window first, so its "exceeded" is no rate
// limit (#1944).
func StreamStatus(msg string) int {
	l := strings.ToLower(msg)
	switch {
	case TooLong(msg):
		return http.StatusBadRequest
	case strings.Contains(l, "overloaded"), demandWords.MatchString(msg) && !spentWords.MatchString(msg):
		return 529
	case streamCreditWords.MatchString(msg) && !strings.Contains(l, "rate"):
		return http.StatusPaymentRequired
	case strings.Contains(l, "rate_limit"), strings.Contains(l, "rate limit"), strings.Contains(l, "too many"), streamQuotaWords.MatchString(msg):
		return http.StatusTooManyRequests
	case strings.Contains(l, "invalid"), strings.Contains(l, "context_length"), strings.Contains(l, "too long"):
		return http.StatusBadRequest
	}
	return http.StatusBadGateway
}
