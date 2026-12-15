package claudebridge

import (
	"os"
	"paddock/internal/claudetui"
	"time"
)

// RunMode is how an account's Claude Code runs actually ran
// (claudetui.RunMode).
type RunMode = claudetui.RunMode

// NotePrint is the page's line for an account whose runs fell back to -p.
const NotePrint = claudetui.NotePrint

// why a run is what it is
const (
	whyPrintChosen = claudetui.WhyPrintChosen
	whyImages      = "the conversation has images"
	whyNoTap       = "this Claude Code loads no tap, so replies arrive a whole message at a time"
	whyStalled     = "the interactive mode stalled waiting on a tool call"
	whyUntaken     = "the interactive mode didn't take the message pasted into it"
)

// tuiFailure is an account's interactive mode not taking images: its turns
// with images run -p until then, or until Claude Code's version changes.
type tuiFailure struct {
	version string
	until   time.Time
	why     string
}

// clock is the bridge's time for its backoff: claudetui's, which a test
// sets.
func clock() time.Time { return claudetui.Clock() }

// tuiFailed keeps that the account's interactive mode failed on version,
// and says for how long the account runs -p (claudetui.Steps).
func (b *Bridge) tuiFailed(configDir, version, why string) time.Duration {
	return b.tui.Failed(configDir, version, why)
}

// tuiWorked forgets the account's failures: its interactive mode gave a
// reply.
func (b *Bridge) tuiWorked(configDir string) { b.tui.Worked(configDir) }

// imagesOffFor is how long an account's turns with images run as -p after
// its interactive mode didn't take an image pasted into it (magpie's
// unpastedFor): a terminal that doesn't pass a paste through stays so, and
// each try costs a Claude Code's start and pasteWait.
const imagesOffFor = 12 * time.Hour

// imagesFailed keeps that the account's interactive mode didn't take an
// image on version.
func (b *Bridge) imagesFailed(configDir, version string) {
	b.mu.Lock()
	b.imagesDown[configDir] = tuiFailure{version: version, until: clock().Add(imagesOffFor), why: whyImages}
	b.mu.Unlock()
}

// imagesOff says the account's turns with images run as -p for now.
func (b *Bridge) imagesOff(configDir, version string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	f, ok := b.imagesDown[configDir]
	return ok && f.version == version && clock().Before(f.until)
}

// tuiResting is why the account runs -p for now after its interactive
// mode failed on version, "" when it is to be tried.
func (b *Bridge) tuiResting(configDir, version string) string {
	return b.tui.Resting(configDir, version)
}

// RunModeOf is how the latest run of the account at configDir ran; false
// when it has had none since the bridge started.
func (b *Bridge) RunModeOf(configDir string) (RunMode, bool) { return b.tui.Last(configDir) }

func (b *Bridge) setMode(configDir string, m RunMode) { b.tui.Ran(configDir, m) }

// version is the version of the Claude Code at bin, "" when it can't be
// read (claudetui.Version, asked in the bridge's environment).
func (b *Bridge) version(bin string) string {
	return claudetui.Version(bin, cleanEnv(os.Environ(), b.opt.Env, ""))
}
