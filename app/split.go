package main

import (
	"context"

	"paddock/app/client"
)

// Split (CONCEPTS.md §5.1): suggest lines, preview their context packs,
// start them, show what was split out, join lines back. The mock source
// has it all; agentd's endpoints come with the backend (docs/PLAN.md), so
// until then other sources say they are not supported.

func (p *Paddock) splitter() (client.Splitter, error) {
	if s, ok := p.source().(client.Splitter); ok {
		return s, nil
	}
	return nil, client.ErrUnsupported
}

// SuggestSplit proposes lines for a conversation or a selection of it.
func (p *Paddock) SuggestSplit(ctx context.Context, sessionID string, sel client.SplitSelection) ([]client.SplitLine, error) {
	s, err := p.splitter()
	if err != nil {
		return nil, err
	}
	return s.SuggestSplit(ctx, sessionID, sel)
}

// PreviewSplit fills the lines' context packs for review.
func (p *Paddock) PreviewSplit(ctx context.Context, sessionID string, lines []client.SplitLine) ([]client.SplitLine, error) {
	s, err := p.splitter()
	if err != nil {
		return nil, err
	}
	return s.PreviewSplit(ctx, sessionID, lines)
}

// StartSplit starts the lines with their (edited) context packs and
// returns the new sessions.
func (p *Paddock) StartSplit(ctx context.Context, sessionID string, req client.SplitRequest) ([]string, error) {
	s, err := p.splitter()
	if err != nil {
		return nil, err
	}
	return s.SplitLines(ctx, sessionID, req)
}

// SplitState is what a conversation shows of its splits: the lines folded
// out of it, their results, and an agent's suggestion to split.
func (p *Paddock) SplitState(ctx context.Context, sessionID string) (*client.SplitState, error) {
	s, err := p.splitter()
	if err != nil {
		return nil, err
	}
	return s.SplitState(ctx, sessionID)
}

// DismissSplitHint hides an agent's suggestion to split.
func (p *Paddock) DismissSplitHint(ctx context.Context, sessionID string) error {
	s, err := p.splitter()
	if err != nil {
		return err
	}
	return s.DismissSplitHint(ctx, sessionID)
}

// Rejoin joins lines back into the conversation: code and/or a digest.
func (p *Paddock) Rejoin(ctx context.Context, sessionID string, in client.RejoinInput) (string, error) {
	s, err := p.splitter()
	if err != nil {
		return "", err
	}
	return s.Rejoin(ctx, sessionID, in)
}
