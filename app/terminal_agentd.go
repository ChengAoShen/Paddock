//go:build !ios && !android

package main

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/ui"

	"paddock/internal/agentd"
)

// agentdTerminals are session terminals kept by the Hub's agentd: the
// terminal here is one viewer of them. agentd keeps the size, so the
// screen takes the size agentd has (ResizeByConn): the view asks for the
// size it fits, and other viewers' resizes come back through OnResize.
type agentdTerminals struct{}

type agentdTerm struct {
	t  *terminal.Terminal
	tc *agentd.TermConn
}

// sizedConn tells agentd the size the view fits and, since agentd does
// not echo a viewer's own resize back, gives the screen that size too.
// A read-only viewer's size is ignored by agentd: its screen keeps
// agentd's size.
type sizedConn struct {
	*agentd.TermConn
	term atomic.Pointer[terminal.Terminal]
}

func (c *sizedConn) Resize(cols, rows int) error {
	if c.Readonly() {
		return nil
	}
	if err := c.TermConn.Resize(cols, rows); err != nil {
		return err
	}
	if t := c.term.Load(); t != nil {
		t.Resize(cols, rows)
	}
	return nil
}

func (agentdTerminals) Open(s termSpec) (termSession, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	tc, err := attachTerminal(ctx, agentd.TermOpen{Session: s.Session, Name: s.Agentd, SignIn: s.SignIn, Home: s.Home})
	if err != nil {
		return nil, err
	}
	conn := &sizedConn{TermConn: tc}
	t, err := terminal.New(terminal.Options{Conn: conn, ResizeByConn: true, NoExitMessage: true, Theme: terminal.DarkTheme()})
	if err != nil {
		tc.Close()
		return nil, err
	}
	conn.term.Store(t)
	tc.OnResize(func(cols, rows int) { t.Resize(cols, rows) })
	if i := tc.Info(); i.Cols > 0 && i.Rows > 0 {
		t.Resize(i.Cols, i.Rows)
	}
	return &agentdTerm{t: t, tc: tc}, nil
}

func (a *agentdTerm) View(c *ui.Context) ui.Element { return terminal.View(c, a.t) }
func (a *agentdTerm) Close()                        { a.t.Close() }
func (a *agentdTerm) Done() <-chan struct{}         { return a.t.Done() }
func (a *agentdTerm) Exit() (int, bool)             { return a.tc.ExitCode() }
func (a *agentdTerm) Readonly() bool                { return a.tc.Readonly() }

func init() { hubTerminals = agentdTerminals{} }
