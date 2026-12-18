package providers

import "paddock/internal/claudebridge"

// Drop ends the Claude Code runs kept for a Paddock session whose
// conversation is over (claudebridge.Bridge.Drop); it says how many.
func (p *ClaudeProvider) Drop(session string) int { return p.bridge.Drop(session) }

// ClaudeQuestion is a question an account's Claude Code asks in place of
// its prompt, waiting on the person (claudebridge question.go), with the
// account it is for.
type ClaudeQuestion struct {
	claudebridge.Question
	Provider     string `json:"provider"`
	AccountID    string `json:"account_id,omitempty"`
	AccountLabel string `json:"account_label,omitempty"`
}

// account is the account whose config folder is dir.
func (p *ClaudeProvider) accountOf(dir string) *Account {
	for _, a := range p.Accounts() {
		if p.dir(a.ID) == dir {
			return a
		}
	}
	return nil
}

// ClaudeQuestions are the questions the accounts' Claude Code waits on.
func (p *ClaudeProvider) ClaudeQuestions() []ClaudeQuestion {
	var out []ClaudeQuestion
	for _, q := range p.bridge.Questions() {
		cq := ClaudeQuestion{Question: q, Provider: p.id}
		if a := p.accountOf(q.Account); a != nil {
			cq.AccountID, cq.AccountLabel = a.ID, a.Label
		}
		out = append(out, cq)
	}
	return out
}

// AnswerClaudeQuestion presses option n of question id; dismiss (n 0)
// ends its process with nothing pressed.
func (p *ClaudeProvider) AnswerClaudeQuestion(id string, n int) error {
	if n == 0 {
		return p.bridge.Dismiss(id)
	}
	return p.bridge.Answer(id, n)
}

// ClaudePrinted is session's latest turn that ran -p where the
// interactive mode was to run, with its account's label.
func (p *ClaudeProvider) ClaudePrinted(session string) (claudebridge.Printed, string, bool) {
	pr, ok := p.bridge.PrintedFor(session)
	if !ok {
		return pr, "", false
	}
	label := ""
	if a := p.accountOf(pr.Account); a != nil {
		label = a.Label
	}
	return pr, label, true
}

// RetryInteractive has session's next turn try the interactive mode again
// (claudebridge.Bridge.RetryInteractive).
func (p *ClaudeProvider) RetryInteractive(session string) bool {
	return p.bridge.RetryInteractive(session)
}
