package agentd

import (
	"context"
	"os"
	"path/filepath"

	"paddock/internal/acp"
	"paddock/internal/agentcfg"
)

// Asking before the writes of a program that does not ask.
//
// Kimi Code 2.9.1 writes and edits the files of a git workspace without
// asking in the mode "ask before changes" picks, and offers nothing that
// makes only the conversations Paddock starts ask (no config path, flag
// or variable but KIMI_CODE_HOME, which moves its sign-in and sessions
// too). Earlier versions wrote ask rules into the person's own Kimi
// config, which made Kimi ask in their terminal as well. Its writes come
// through Paddock (fs/write_text_file), so Paddock asks there instead:
// the request goes through the session's mode and rules like any other,
// so in "edit" and "bypass" it is answered at once. A write Kimi asked
// for itself (outside the workspace, a sensitive file) is not asked twice.

// writeGrants are the writes the person already allowed: Allowed the
// program's own requests for an edit answered yes, not yet written;
// Always set once one was allowed for the rest of the session.
type writeGrants struct {
	allowed int
	always  bool
}

// asksWrites reports whether Paddock asks before the session's writes.
func (s *Session) asksWrites() bool {
	a := agentcfg.Find(s.agent.ID)
	return a != nil && a.WritesUnasked
}

// noteWriteAllowed records the program's own request for an edit that
// was allowed: its write is not asked again.
func (s *Session) noteWriteAllowed(req acp.RequestPermissionRequest, out acp.PermissionOutcome) {
	if !s.asksWrites() || out.Outcome != "selected" {
		return
	}
	tc := s.knownCall(req.ToolCall)
	if tc.Kind != "edit" && tc.Title != "Write" && tc.Title != "Edit" {
		return
	}
	for _, o := range req.Options {
		if o.OptionID != out.OptionID {
			continue
		}
		s.mu.Lock()
		switch o.Kind {
		case acp.AllowOnce:
			s.writes.allowed++
		case acp.AllowAlways:
			s.writes.always = true
		}
		s.mu.Unlock()
	}
}

// AskWrite implements acp.WriteAsker.
func (s *Session) AskWrite(ctx context.Context, req acp.WriteTextFileRequest) error {
	if !s.asksWrites() {
		return nil
	}
	s.mu.Lock()
	if s.writes.always {
		s.mu.Unlock()
		return nil
	}
	if s.writes.allowed > 0 {
		s.writes.allowed--
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	diff := acp.ToolCallContent{Type: "diff", Path: req.Path, NewText: req.Content}
	if old, err := os.ReadFile(req.Path); err == nil {
		o := string(old)
		diff.OldText = &o
	}
	title := "Write " + filepath.Base(req.Path)
	tc := acp.ToolCall{ToolCallID: "paddock-write-" + newID(), Title: title, Kind: "edit", Status: "pending",
		Locations: []acp.ToolCallLocation{{Path: req.Path}}, Content: []acp.ToolCallContent{diff}}
	out, err := s.requestPermission(ctx, acp.RequestPermissionRequest{SessionID: req.SessionID, ToolCall: tc, Options: []acp.PermissionOption{
		{OptionID: "allow", Name: "Allow", Kind: acp.AllowOnce},
		{OptionID: "always", Name: "Allow for this conversation", Kind: acp.AllowAlways},
		{OptionID: "reject", Name: "Reject", Kind: acp.RejectOnce}}})
	if err != nil {
		return err
	}
	switch out.OptionID {
	case "allow":
		return nil
	case "always":
		s.mu.Lock()
		s.writes.always = true
		s.mu.Unlock()
		return nil
	}
	return &acp.RPCError{Code: acp.CodeInternal, Message: "The person did not allow this change to " + req.Path}
}
