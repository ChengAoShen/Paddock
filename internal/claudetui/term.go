package claudetui

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unicode/utf8"
)

// The terminal an interactive Claude Code runs in: a pseudo-terminal on
// macOS and Linux (term_unix.go, creack/pty), a pseudo console on Windows
// (term_windows.go, ConPTY). What Claude Code draws is kept as drawn since
// the screen was last cleared (Plain) and on a grid as it stands (Now);
// what is typed is written to it. Ported from magpie's internal/tuidrive
// (github.com/yetone/magpie, MIT), cut down to what the Claude Code driver
// needs.

// termCols and termRows are the terminal's size, the grid's too: a grid
// of another size misreads the screen (magpie #4988).
const (
	termCols = 200
	termRows = 50
)

// Term is a terminal a program runs in.
type Term struct {
	pty  io.ReadWriter
	stop func() // asks the program to end, then makes it (platform)

	mu      sync.Mutex
	screen  []byte
	grid    *grid
	changed chan struct{}
	cleared time.Time

	exited   chan struct{}
	exit     error
	readDone chan struct{}
	nread    atomic.Int64
}

func newTerm() *Term {
	return &Term{changed: make(chan struct{}, 1), exited: make(chan struct{}), readDone: make(chan struct{})}
}

// Write types p to the program.
func (t *Term) Write(p []byte) (int, error) { return t.pty.Write(p) }

// Keys types s.
func (t *Term) Keys(s string) error {
	_, err := io.WriteString(t.pty, s)
	return err
}

// Stop asks the program to end, and makes it after 3s.
func (t *Term) Stop() { t.stop() }

// Changed ticks when something was drawn since it was last read.
func (t *Term) Changed() <-chan struct{} { return t.changed }

// Exited closes once the program has ended (Exit).
func (t *Term) Exited() <-chan struct{} { return t.exited }

// Exit is how the program ended, once Exited is closed.
func (t *Term) Exit() error { return t.exit }

// ended records how the program ended once what it drew before is read:
// its exit can be seen before its last bytes are (magpie #5283). A
// terminal that stays open (Windows) is read until it goes quiet; 2s at
// most.
func (t *Term) ended(err error, open bool) {
	limit := time.After(2 * time.Second)
	for last := int64(0); ; {
		var tick <-chan time.Time
		if open {
			tick = time.After(250 * time.Millisecond)
		}
		select {
		case <-t.readDone:
		case <-limit:
		case <-tick:
			if n := t.nread.Load(); n == 0 || n != last {
				last = n
				continue
			}
		}
		break
	}
	t.exit = err
	close(t.exited)
}

// read keeps what is drawn and answers the two queries Claude Code waits
// on: where the cursor is, and what terminal it is.
func (t *Term) read() {
	defer close(t.readDone)
	buf := make([]byte, 64<<10)
	for {
		n, err := t.pty.Read(buf)
		if n > 0 {
			t.nread.Add(int64(n))
			d := buf[:n]
			if bytes.Contains(d, []byte("\x1b[6n")) {
				_ = t.Keys("\x1b[1;1R")
			}
			if bytes.Contains(d, []byte("\x1b[c")) || bytes.Contains(d, []byte("\x1b[0c")) {
				_ = t.Keys("\x1b[?62;c")
			}
			t.feed(d)
		}
		if err != nil {
			// a master read non-blocking with nothing yet is not its end
			// (magpie #4834)
			if errors.Is(err, syscall.EAGAIN) {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			return
		}
	}
}

func (t *Term) feed(d []byte) {
	t.mu.Lock()
	t.screen = append(t.screen, d...)
	if len(t.screen) > 256<<10 {
		t.screen = append([]byte(nil), t.screen[len(t.screen)-128<<10:]...)
	}
	if t.grid == nil {
		t.grid = newGrid(termCols, termRows)
	}
	t.grid.draw(d)
	t.mu.Unlock()
	select {
	case t.changed <- struct{}{}:
	default:
	}
}

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?<>=]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[P^_][^\x1b]*\x1b\\|\x1b.`)

// Plain is what was drawn since the screen was last cleared, escapes out.
func (t *Term) Plain() string {
	t.mu.Lock()
	b := string(t.screen)
	t.mu.Unlock()
	return ansiRE.ReplaceAllString(b, " ")
}

// ClearScreen forgets what was drawn so far; the grid keeps the screen.
func (t *Term) ClearScreen() {
	t.mu.Lock()
	t.screen = t.screen[:0]
	t.cleared = time.Now()
	t.mu.Unlock()
}

// Seen is what was drawn since the screen was cleared, or the screen as
// it stands once nothing has been drawn for a while after a key: the key
// was turned away and nothing will be drawn for it.
func (t *Term) Seen() string {
	p := t.Plain()
	if strings.TrimSpace(p) != "" {
		return p
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.grid == nil || time.Since(t.cleared) < 1500*time.Millisecond {
		return p
	}
	return t.grid.text()
}

// Now is the screen as it stands.
func (t *Term) Now() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.grid == nil {
		return ""
	}
	return t.grid.text()
}

// LastScreen is the end of what was drawn, for an error to quote, without
// the lines boxes are drawn with.
func (t *Term) LastScreen() string {
	if t == nil {
		return "nothing on its screen"
	}
	p := words(t.Plain())
	if p == "" {
		p = words(t.Now())
	}
	if p == "" {
		return fmt.Sprintf("nothing on its screen (%d bytes read)", t.nread.Load())
	}
	if len(p) > 600 {
		p = p[len(p)-600:]
		for i := 0; i < utf8.UTFMax && len(p) > 0 && !utf8.RuneStart(p[0]); i++ {
			p = p[1:]
		}
	}
	return p
}

func words(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		if r >= 0x2500 && r <= 0x259F || r >= 0x23BA && r <= 0x23BD {
			return ' '
		}
		return r
	}, s)), " ")
}
