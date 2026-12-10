package pool

import (
	"regexp"
	"strings"
)

// tooLongRe is the words vendors say a conversation past the model's
// window with, as magpie reads them (internal/gateway/gateway.go tooLong,
// tooLongRe; its #1944): the ChatGPT backend's response.failed
// "context_length_exceeded", Anthropic's "prompt is too long", the
// OpenAI-style "maximum context length", z.ai's and others' Chinese.
var tooLongRe = regexp.MustCompile(`(?i)context_length_exceeded|context_window_exceeded|prompt is too long|prompt too long|input is too long|(exceeds?|exceeded|over|beyond)( the)?( model'?s?)?( maximum)? context|context (length|limit|window) (exceeded|is exceeded)|maximum context length|too many (input |prompt )?tokens|longer than the model'?s? context length|greater than the context length|input token count.*exceeds the maximum|exceeded (max |maximum )?context length|上下文(长度)?(超|过长)|超(过|出)(了)?(模型)?(的)?(最大)?上下文|(内容|输入|提示词?|prompt|对话|消息)(长度)?\s*(太长|过长|超长)`)

// paceRe says a limit on how fast or how much, not on one prompt's size
// ("Too many tokens, please wait", "tokens per minute"): told the prompt
// is too long, an agent compacts again and again.
var paceRe = regexp.MustCompile(`(?i)rate.?limit|per (minute|hour|day)|\bTP[MD]\b|please wait|try again later|throttl|速率|频繁|限流|并发|稍后(再试|重试)`)

// TooLong says an upstream's error is the conversation no longer fitting
// the model's window: the request's fault, not the account's, so no
// account rests for it and no other is asked (each would refuse it the
// same), and the agent is told so in words it compacts on. One about
// max_tokens is left alone: the reply's allowance is what is too big.
func TooLong(msg string) bool {
	m := strings.ToLower(msg)
	if strings.Contains(m, "max_tokens") || strings.Contains(m, "max_output_tokens") || strings.Contains(m, "max_completion_tokens") {
		return false
	}
	if paceRe.MatchString(msg) {
		return false
	}
	return tooLongRe.MatchString(msg)
}
