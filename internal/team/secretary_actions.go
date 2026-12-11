package team

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// SecretaryAction is a proposal for the person to carry out.
type SecretaryAction struct {
	ID          string    `json:"id"`
	Action      string    `json:"action"`
	ApprovalIDs []string  `json:"approval_ids,omitempty"`
	Decision    string    `json:"decision,omitempty"`
	Session     string    `json:"session,omitempty"`
	Target      string    `json:"target,omitempty"`
	Text        string    `json:"text,omitempty"`
	Reason      string    `json:"reason"`
	Created     time.Time `json:"created"`
	Outcome     string    `json:"outcome,omitempty"`
}

func (svc *secretarySvc) secActions(session string) []SecretaryAction {
	var list []SecretaryAction
	if data, err := svc.h.db.GetKV("secretary/actions/" + session); err == nil {
		_ = json.Unmarshal([]byte(data), &list)
	}
	return list
}

func (svc *secretarySvc) secSuggestAction(self, action string, ids []string, decision, session, message, reason string) (mcpbus.Result, error) {
	card := SecretaryAction{ID: store.NewID("sa_"), Action: action, Reason: secClip(reason, 300)}
	if card.Reason == "" {
		return mcpbus.Errorf("give a short reason"), nil
	}
	switch action {
	case "approval":
		d, ok := normAllow(decision)
		if !ok || len(ids) == 0 || len(ids) > 20 {
			return mcpbus.Errorf("provide 1 to 20 approval IDs and a decision of allow or reject"), nil
		}
		card.Decision = d
		for _, id := range ids {
			a, err := svc.secFind(self, id)
			if err != nil {
				return mcpbus.Errorf("%v", err), nil
			}
			if a.Type != agentd.ApprovalPermission || len(a.Danger) > 0 {
				return mcpbus.Errorf("use an open suggestion for requests that need individual review"), nil
			}
			if !slices.Contains(card.ApprovalIDs, id) {
				card.ApprovalIDs = append(card.ApprovalIDs, id)
			}
		}
	case "message", "stop", "resume", "open":
		target, err := svc.secTarget(self, session)
		if err != nil {
			return mcpbus.Errorf("%v", err), nil
		}
		card.Session, card.Target = target.ID, firstNonEmpty(target.Name, target.Title, target.ID)
		if action == "message" {
			card.Text = strings.TrimSpace(message)
			if card.Text == "" || len(card.Text) > 4000 {
				return mcpbus.Errorf("provide a message of 1 to 4000 bytes"), nil
			}
		}
	default:
		return mcpbus.Errorf("unknown action %q", action), nil
	}
	svc.mu.Lock()
	defer svc.mu.Unlock()
	card.Created = time.Now().UTC()
	list := append(svc.secActions(self), card)
	if len(list) > 100 {
		list = list[len(list)-100:]
	}
	data, err := json.Marshal(list)
	if err != nil {
		return mcpbus.Result{}, err
	}
	if err := svc.h.db.PutKV("secretary/actions/"+self, string(data)); err != nil {
		return mcpbus.Result{}, err
	}
	return mcpbus.Text("suggestion recorded for the person's next reply card: " + card.ID), nil
}

// completeSecretaryAction records a successful click after the client action.
func (svc *secretarySvc) completeSecretaryAction(id, outcome string) error {
	svc.mu.Lock()
	defer svc.mu.Unlock()
	session := svc.SecretaryID()
	list := svc.secActions(session)
	for i := range list {
		card := &list[i]
		if card.ID != id {
			continue
		}
		valid := outcome == card.Action
		if card.Action == "approval" {
			valid = outcome == "allow" || outcome == "reject"
		}
		if !valid {
			return fmt.Errorf("invalid suggestion outcome")
		}
		if card.Outcome != "" {
			return nil
		}
		card.Outcome = outcome
		data, err := json.Marshal(list)
		if err != nil {
			return err
		}
		return svc.h.db.PutKV("secretary/actions/"+session, string(data))
	}
	return notFound(fmt.Errorf("no suggestion %s", id))
}
