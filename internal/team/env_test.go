package team

import (
	"testing"

	"paddock/internal/agentd"
	"paddock/internal/mcpbus"
	"paddock/internal/store"
)

// The env's helpers are teamtest's.

func (e *env) putJSON(t *testing.T, path string, body, v any) int {
	t.Helper()
	return e.bench().PutJSON(t, path, body, v)
}

func (e *env) call(t *testing.T, session, tool string, args any) mcpbus.Result {
	t.Helper()
	return e.bench().Call(t, session, tool, args)
}

func (e *env) worker(t *testing.T) agentd.Meta { t.Helper(); return e.bench().Worker(t) }

// pending waits for an approval of session and returns it.
func (e *env) pending(t *testing.T, session string) agentd.Approval {
	t.Helper()
	return e.bench().Pending(t, session)
}

// project is a project of a fresh git repository.
func (e *env) project(t *testing.T) store.Project { t.Helper(); return e.bench().Project(t) }

func (e *env) postCode(t *testing.T, path string, body any) int {
	t.Helper()
	return e.bench().PostCode(t, path, body)
}

func (e *env) del(t *testing.T, path string) int {
	t.Helper()
	return e.bench().Status(t, "DELETE", path)
}
