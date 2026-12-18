package gateway

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"paddock/internal/claudebridge"
	"paddock/internal/claudetui"
	"paddock/internal/providers"
)

// What the Claude bridge hands up to the person (claudebridge question.go):
//
//	GET  /paddock/claude/questions[?session=S]   the questions accounts' Claude Code waits on
//	                                             (those told to session S): {"questions": [...]}
//	POST /paddock/claude/questions/{id}          {"option": n} presses option n's number;
//	                                             {"dismiss": true} ends its process, nothing pressed.
//	                                             404 gone, 409 the screen shows another question
//	                                             (nothing pressed), 400 no such option
//	GET  /paddock/claude/sessions/{session}/printed  the session's latest turn that ran -p where
//	                                             the interactive mode was to run: {account, why, at}; 404 none
//	POST /paddock/claude/sessions/{session}/retry    its next turn tries the interactive mode again
//	                                             (backoff forgotten, its -p runs ended): {"retried": bool}
//
// A turn that meets a question fails with the bridge's answer, passed on
// as it is (400, X-Should-Retry false, its message beginning with
// claudetui.AskedMark): no other account is tried and none rests.

// claudeAsker is a provider whose Claude Code may ask the person.
type claudeAsker interface {
	ClaudeQuestions() []providers.ClaudeQuestion
	AnswerClaudeQuestion(id string, n int) error
	ClaudePrinted(session string) (claudebridge.Printed, string, bool)
	RetryInteractive(session string) bool
}

func (g *Gateway) askers() []claudeAsker {
	var out []claudeAsker
	for _, p := range g.provs() {
		if a, ok := p.(claudeAsker); ok {
			out = append(out, a)
		}
	}
	return out
}

// ClaudeQuestion is a question as the API lists it.
type ClaudeQuestion struct {
	providers.ClaudeQuestion
	// ToldAt is when the session asked about was last told of it.
	ToldAt time.Time `json:"told_at,omitzero"`
}

func (g *Gateway) claudeQuestions(w http.ResponseWriter, r *http.Request) {
	session := r.URL.Query().Get("session")
	out := []ClaudeQuestion{}
	for _, a := range g.askers() {
		for _, q := range a.ClaudeQuestions() {
			told, ok := q.Told[session]
			if session != "" && !ok {
				continue
			}
			out = append(out, ClaudeQuestion{ClaudeQuestion: q, ToldAt: told})
		}
	}
	askReply(w, http.StatusOK, map[string]any{"questions": out})
}

func (g *Gateway) answerClaudeQuestion(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Option  int  `json:"option"`
		Dismiss bool `json:"dismiss"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<16)).Decode(&req); err != nil || (req.Option <= 0 && !req.Dismiss) {
		askReply(w, http.StatusBadRequest, map[string]string{"error": `send {"option": n} or {"dismiss": true}`})
		return
	}
	n := req.Option
	if req.Dismiss {
		n = 0
	}
	id := r.PathValue("id")
	err := claudebridge.ErrNoQuestion
	for _, a := range g.askers() {
		if err = a.AnswerClaudeQuestion(id, n); !errors.Is(err, claudebridge.ErrNoQuestion) {
			break
		}
	}
	switch {
	case err == nil:
		askReply(w, http.StatusOK, map[string]bool{"ok": true})
	case errors.Is(err, claudebridge.ErrNoQuestion):
		askReply(w, http.StatusNotFound, map[string]string{"error": err.Error()})
	case errors.Is(err, claudetui.ErrQuestionChanged):
		askReply(w, http.StatusConflict, map[string]string{"error": err.Error()})
	default:
		askReply(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
	}
}

func (g *Gateway) claudePrinted(w http.ResponseWriter, r *http.Request) {
	session := r.PathValue("session")
	for _, a := range g.askers() {
		if p, label, ok := a.ClaudePrinted(session); ok {
			askReply(w, http.StatusOK, map[string]any{"account": label, "why": p.Why, "at": p.At})
			return
		}
	}
	askReply(w, http.StatusNotFound, map[string]string{"error": "no turn of the session ran -p"})
}

func (g *Gateway) claudeRetry(w http.ResponseWriter, r *http.Request) {
	retried := false
	for _, a := range g.askers() {
		retried = a.RetryInteractive(r.PathValue("session")) || retried
	}
	askReply(w, http.StatusOK, map[string]bool{"retried": retried})
}

// questionMessage is the message of the bridge's question answer (body).
func questionMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return string(body)
}

func askReply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
