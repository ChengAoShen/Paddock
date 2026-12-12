package agentd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"paddock/internal/acp"
	"paddock/internal/checkcmd"
)

// A session's goal: one sentence the agent works on until it is met. It is
// one thing to the person whoever runs it:
//
//   - the program's own goal where the program has one (it lists a "goal"
//     command: Claude Code's /goal, Codex's /goal). Setting it sends
//     "/goal <objective>" as a turn; pausing and stopping go through the
//     goal request (acp.GoalMethod) where the program takes it, else
//     "/goal clear" (Claude Code has no pause). The state is what the
//     program reports (goal_update: Paddock's Codex driver). A program that
//     reports none (the ACP adapters tell their goal only to JetBrains AIR;
//     Claude Code keeps its checker's verdict in its transcript, not in its
//     stream-json) is asked with the objective (goalNote) to end its last
//     reply with the line "GOAL DONE" or "GOAL BLOCKED: why"; once its
//     goal's turn has ended and it has been quiet for goalQuiet, that line
//     decides: done, failed, or with neither paused as unconfirmed. Silence
//     alone never makes a goal done.
//   - otherwise Paddock's rounds: the goal goes as a prompt that asks the
//     agent for the same line; after each round's turn Paddock reads the
//     reply and sends the next round, up to MaxRounds, then pauses.
//
// A goal may have a check: a shell command run in the session's folder
// once the agent (or the program) says the goal is done. Only its exit 0
// makes the goal done. Otherwise its last lines go with the next round
// (Paddock's), or the program's goal is set again with them, up to
// MaxRounds (defaultGoalRounds for a program's); then it pauses as
// GoalReasonCheck.
//
// The goal is in the session's meta and comes as a "goal" event whenever
// it changes (null: none).

// Goal states.
const (
	GoalRunning = "running"
	GoalPaused  = "paused"
	GoalDone    = "done"
	GoalStopped = "stopped"
	GoalFailed  = "failed"
)

// Who runs a goal.
const (
	GoalByProgram = "program"
	GoalByPaddock = "paddock"
)

// Why a goal paused or failed (SessionGoal.Reason), for the app to say in
// its words; Note carries the agent's or the error's own.
const (
	GoalReasonRounds    = "rounds"    // Paddock's rounds ran out
	GoalReasonCancelled = "cancelled" // its turn was stopped
	GoalReasonBlocked   = "blocked"   // the agent says it cannot go on
	GoalReasonError     = "error"     // its turn failed
	GoalReasonRestart   = "restart"   // Paddock or the agent restarted
	GoalReasonLimited   = "limited"   // the program's own usage or budget limit
	// The program's goal stopped working without the agent saying it was
	// met (or blocked).
	GoalReasonUnconfirmed = "unconfirmed"
	// The goal's check kept failing after the agent said it was done.
	GoalReasonCheck = "check"
)

// EventGoal is the goal as it now is: a SessionGoal, or null.
const EventGoal = "goal"

// OriginGoal marks the prompts the goal sends (PromptRecord.Origin).
const OriginGoal = "goal"

// The lines the agent ends its goal's reply with: its verdict.
const (
	goalDoneLine    = "GOAL DONE"
	goalBlockedLine = "GOAL BLOCKED"
)

// goalNote goes after a program's objective. The program's goal machinery
// takes it as part of the goal: Claude Code's checker model judges the
// objective as its condition, so the note says the blocked line ends the
// goal too. It is one line that begins with neither verdict, so the
// program's echo of the objective ("Goal set: …") is never read as one.
const goalNote = "(Paddock: when the goal is fully met and checked, end your final reply with a line that says only " + goalDoneLine +
	". If it cannot be met without the person, end it instead with a line \"" + goalBlockedLine + ": <why>\"; that line also ends the goal.)"

var (
	// defaultGoalRounds is how many rounds Paddock runs before it pauses
	// (and how many more a resume gives).
	defaultGoalRounds = 10
	// goalQuiet is how long a program that reports no goal state stays
	// quiet after its goal's turn before its verdict is read.
	goalQuiet = 10 * time.Second
	// goalDecideWait is how long after the agent is up Paddock waits for
	// its commands before it decides the program has no goal of its own.
	goalDecideWait = 5 * time.Second
	// goalCheckTimeout bounds a goal's check command.
	goalCheckTimeout = 10 * time.Minute
	// goalTaskHold is how long a program's goal, its agent idle and quiet,
	// waits on background tasks still listed as running before its verdict
	// is read.
	goalTaskHold = 30 * time.Minute
)

// goalMark begins the prompts of Paddock's rounds: a note of Paddock's
// (app/client ReadPaddockNote), not the person's words.
const goalMark = "[Paddock goal] "

// SessionGoal is a session's goal, the one shape the app draws.
type SessionGoal struct {
	Objective string `json:"objective"`
	// By is GoalByProgram or GoalByPaddock; empty for the moment between
	// setting it and the agent being up.
	By    string `json:"by,omitempty"`
	State string `json:"state"`
	// Round is Paddock's round (1 on); 0 for a program's goal.
	Round     int       `json:"round,omitempty"`
	MaxRounds int       `json:"max_rounds,omitempty"`
	Started   time.Time `json:"started"`
	Ended     time.Time `json:"ended,omitzero"`
	Reason    string    `json:"reason,omitempty"`
	Note      string    `json:"note,omitempty"`
	// What the program reports it used on it (Codex), when it does.
	TokensUsed int64 `json:"tokens_used,omitempty"`
	Seconds    int64 `json:"seconds,omitempty"`
	// Check is the command that must exit 0 for the goal to be done;
	// Checking while it runs; Checks counts its failures.
	Check    string `json:"check,omitempty"`
	Checking bool   `json:"checking,omitempty"`
	Checks   int    `json:"checks,omitempty"`
}

// GoalRequest is POST /v1/sessions/{id}/goal's body: Action is set,
// pause, resume or stop ("clear" is stop); Objective the goal, to set;
// MaxRounds caps Paddock's rounds (default defaultGoalRounds); Check, to
// set, a shell command that must exit 0 for the goal to be done.
type GoalRequest struct {
	Action    string `json:"action"`
	Objective string `json:"objective,omitempty"`
	MaxRounds int    `json:"max_rounds,omitempty"`
	Check     string `json:"check,omitempty"`
	// Images, to set, go with the prompt that starts the goal.
	Images []ImageInput `json:"images,omitempty"`
}

// Goal sets, pauses, resumes or stops the session's goal. It answers at
// once: a goal set before the agent is up starts when it is.
func (m *Manager) Goal(ctx context.Context, id string, req GoalRequest) error {
	if r := m.remote(id); r != nil {
		return r.SessionDo(ctx, id, http.MethodPost, "goal", req)
	}
	switch req.Action {
	case "set", "pause", "resume", "stop", "clear":
	default:
		return badRequest(fmt.Errorf("unknown goal action %q (set, pause, resume, stop)", req.Action))
	}
	req.Objective = strings.TrimSpace(req.Objective)
	if req.Action == "set" && req.Objective == "" {
		return badRequest(errors.New("a goal needs an objective"))
	}
	s, err := m.mustLive(id)
	if err != nil {
		return err
	}
	switch req.Action {
	case "set":
		imgs, err := m.attachImages(req.Images)
		if err != nil {
			return badRequest(err)
		}
		return s.setGoal(req.Objective, req.MaxRounds, strings.TrimSpace(req.Check), imgs...)
	case "pause":
		return s.endGoal(GoalPaused)
	case "resume":
		return s.resumeGoal()
	}
	return s.endGoal(GoalStopped)
}

// goalCommand is a prompt's "/goal …" as a goal request: "/goal pause",
// "/goal resume", "/goal stop" or "clear", "/goal <objective>". ok is
// false for anything else, "/goal" alone included (the program says its
// goal).
func goalCommand(text string) (GoalRequest, bool) {
	t := strings.TrimSpace(text)
	if !strings.HasPrefix(t, "/goal") {
		return GoalRequest{}, false
	}
	rest := strings.TrimPrefix(t, "/goal")
	if rest == "" || (rest[0] != ' ' && rest[0] != '\n' && rest[0] != '\t') {
		return GoalRequest{}, false
	}
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(rest) {
	case "":
		return GoalRequest{}, false
	case "pause", "resume", "stop", "clear":
		return GoalRequest{Action: strings.ToLower(rest)}, true
	}
	return GoalRequest{Action: "set", Objective: rest}, true
}

// changeGoal replaces the goal with what f makes of a copy of it (the
// goal in meta is never changed in place: a Meta copy may be read
// meanwhile); f returns false to leave it. The caller holds s.mu; it tells
// the change with goalChanged after unlocking.
func (s *Session) changeGoalLocked(f func(g *SessionGoal) bool) (SessionGoal, bool) {
	if s.meta.Goal == nil {
		return SessionGoal{}, false
	}
	g := *s.meta.Goal
	if !f(&g) {
		return g, false
	}
	s.meta.Goal = &g
	return g, true
}

// goalChanged publishes the goal as it now is and saves it.
func (s *Session) goalChanged() {
	s.mu.Lock()
	var raw json.RawMessage = []byte("null")
	if s.meta.Goal != nil {
		raw, _ = json.Marshal(s.meta.Goal)
	}
	s.publishLocked(EventGoal, raw)
	s.mu.Unlock()
	s.save()
}

// setGoal makes objective the session's goal, in place of any it had.
func (s *Session) setGoal(objective string, maxRounds int, check string, images ...Attachment) error {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return errors.New("session is not running; resume it first")
	}
	goalTurn := s.dropGoalPromptsLocked()
	g := &SessionGoal{Objective: objective, State: GoalRunning, Started: time.Now().UTC(), MaxRounds: maxRounds, Check: check}
	s.meta.Goal = g
	s.goalImages = images
	s.stopGoalTimerLocked()
	s.mu.Unlock()
	s.goalChanged()
	if goalTurn {
		_ = s.cancel(cancelKeep) // the old goal's turn: the new one runs next
	}
	go s.beginGoal(g.Started)
	return nil
}

// beginGoal starts the goal set at started once the agent is up: the
// program's own when it lists the goal command (or runs through a built-in
// driver), else Paddock's rounds.
func (s *Session) beginGoal(started time.Time) {
	var up time.Time
	for {
		s.mu.Lock()
		stopped, ready, seen := s.stopped, s.ready, s.cmdsSeen
		s.mu.Unlock()
		if stopped {
			return
		}
		if ready && up.IsZero() {
			up = time.Now()
		}
		if ready && (seen || time.Since(up) >= goalDecideWait) {
			break
		}
		select {
		case <-s.quit:
			return
		case <-time.After(50 * time.Millisecond):
		}
	}
	s.mu.Lock()
	// Paddock's built-in drivers (Claude Code, Codex: both have /goal) list
	// their commands only with the first prompt.
	program := s.goalCmd || s.meta.Driver == "native"
	g, ok := s.changeGoalLocked(func(g *SessionGoal) bool {
		if !g.Started.Equal(started) || g.State != GoalRunning {
			return false // replaced or ended meanwhile
		}
		if program {
			g.By = GoalByProgram
		} else {
			g.By, g.Round = GoalByPaddock, 1
			if g.MaxRounds <= 0 {
				g.MaxRounds = defaultGoalRounds
			}
		}
		return true
	})
	if ok && s.meta.Title == "" {
		// Named after the goal, not its "/goal …" prompt (nor the title
		// Claude Code then gives it, "/goal").
		s.meta.Title, s.meta.TitleKept = PromptTitle(g.Objective), true
	}
	var imgs []Attachment
	if ok {
		imgs, s.goalImages = s.goalImages, nil
	}
	s.mu.Unlock()
	if !ok {
		return
	}
	s.goalChanged()
	_ = s.enqueue(PromptRecord{Text: s.goalPrompt(g, ""), Origin: OriginGoal, Images: imgs}, false)
}

// goalPrompt is what starts the goal, or a round of it: "/goal …" for the
// program's own. failed is what the goal's check said when it last failed.
func (s *Session) goalPrompt(g SessionGoal, failed string) string {
	var check string
	if g.Check != "" {
		check = "After you say " + goalDoneLine + ", Paddock runs `" + g.Check + "` in this folder: the goal is met only when it exits 0."
		if failed != "" {
			check += "\n" + failed
		}
	}
	if g.By == GoalByProgram {
		p := "/goal " + g.Objective + "\n\n" + goalNote
		if check != "" {
			p += "\n\n" + check
		}
		return p
	}
	head := "Work toward this goal until it is fully met."
	if g.Round > 1 {
		head = fmt.Sprintf("Round %d: carry on toward the goal from where you are. Check what is still missing first.", g.Round)
	}
	if check != "" {
		check += "\n\n"
	}
	return goalMark + head + "\n" +
		"When it is fully met and checked, end your reply with a line that says only " + goalDoneLine + ". " +
		"If you cannot go on without the person, end with a line \"" + goalBlockedLine + ": <why>\". " +
		"Otherwise stop when this round's work is done and Paddock sends the next round.\n\n" +
		check + "Goal:\n" + g.Objective
}

// endGoal pauses or stops the goal (state GoalPaused or GoalStopped): its
// waiting prompts are dropped, its running turn stopped, and the
// program's own goal paused or cleared.
func (s *Session) endGoal(state string) error {
	s.mu.Lock()
	if s.meta.Goal == nil {
		s.mu.Unlock()
		return badRequest(errors.New("the session has no goal"))
	}
	was := *s.meta.Goal
	switch {
	case was.State == GoalRunning:
	case state == GoalPaused:
		s.mu.Unlock()
		return nil // it does not run
	case was.State != GoalPaused:
		// Stopping a goal that has ended takes it away.
		s.meta.Goal = nil
		s.mu.Unlock()
		s.goalChanged()
		return nil
	}
	goalTurn := s.dropGoalPromptsLocked()
	idle := !s.running
	s.stopGoalTimerLocked()
	s.changeGoalLocked(func(g *SessionGoal) bool {
		g.State, g.Reason, g.Note, g.Checking = state, "", "", false
		if state == GoalStopped {
			g.Ended = time.Now().UTC()
		}
		return true
	})
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	s.goalChanged()
	// The program works on its goal in turns of its own too: stopped
	// whether or not one of Paddock's runs.
	if was.State == GoalRunning && (goalTurn || (was.By == GoalByProgram && idle)) {
		_ = s.cancel(cancelKeep)
	}
	if was.By != GoalByProgram || c == nil {
		return nil
	}
	action := "clear"
	if state == GoalPaused {
		action = "pause"
	}
	err := s.callAccepted("goals", func(ctx context.Context) error { return c.ControlGoal(ctx, sid, action, "") })
	if err != nil {
		// No goal request, or no pause (Claude Code): its own command
		// clears it, and a resume sets it again.
		s.m.log.Info("goal request refused; clearing with /goal clear", "session", s.Meta().ID, "action", action, "err", err)
		return s.enqueue(PromptRecord{Text: "/goal clear", Origin: OriginGoal}, true)
	}
	return nil
}

// resumeGoal sets a goal that is not running going again: Paddock's rounds
// get as many again as they had; the program's goal is resumed where it
// takes that (and was paused), else set again.
func (s *Session) resumeGoal() error {
	s.mu.Lock()
	if s.meta.Goal == nil {
		s.mu.Unlock()
		return badRequest(errors.New("the session has no goal"))
	}
	if s.meta.Goal.State == GoalRunning {
		s.mu.Unlock()
		return nil
	}
	if s.stopped {
		s.mu.Unlock()
		return errors.New("session is not running; resume it first")
	}
	was := *s.meta.Goal
	g, _ := s.changeGoalLocked(func(g *SessionGoal) bool {
		g.State, g.Reason, g.Note, g.Ended, g.Checking, g.Checks = GoalRunning, "", "", time.Time{}, false, 0
		if g.By == GoalByPaddock {
			g.Round++
			g.MaxRounds = g.Round - 1 + max(defaultGoalRounds, 1)
		}
		return true
	})
	c, sid := s.client, s.meta.ACPSession
	s.mu.Unlock()
	s.goalChanged()
	switch g.By {
	case "":
		go s.beginGoal(g.Started)
		return nil
	case GoalByPaddock:
		return s.enqueue(PromptRecord{Text: s.goalPrompt(g, ""), Origin: OriginGoal}, false)
	}
	// A goal paused as unconfirmed, or on its check, is not paused in the
	// program (its work ended): it is set again.
	if was.State == GoalPaused && was.Reason != GoalReasonUnconfirmed && was.Reason != GoalReasonCheck && c != nil {
		if err := s.callAccepted("goals", func(ctx context.Context) error { return c.ControlGoal(ctx, sid, "resume", "") }); err == nil {
			s.mu.Lock()
			if !s.goalReports {
				s.armGoalTimerLocked(g.Started) // no turn of Paddock's ends it: its quiet does
			}
			s.mu.Unlock()
			return nil
		}
	}
	return s.enqueue(PromptRecord{Text: s.goalPrompt(g, ""), Origin: OriginGoal}, false)
}

// dropGoalPromptsLocked takes the goal's waiting prompts out of the queue
// and says whether the running turn is one of the goal's. The caller
// holds s.mu.
func (s *Session) dropGoalPromptsLocked() bool {
	kept := s.queue[:0:0]
	for _, p := range s.queue {
		if p.Origin != OriginGoal {
			kept = append(kept, p)
		}
	}
	if len(kept) != len(s.queue) {
		s.queue = kept
		s.publishQueueLocked()
	}
	return s.running && s.turnOrigin == OriginGoal
}

// goalTurnStarted notes the turn p starts: its origin, and for a goal's
// prompt an empty reply (a program's goal goes on in turns of its own:
// its reply is all the agent says from here while the goal runs).
func (s *Session) goalTurnStarted(p PromptRecord) {
	s.mu.Lock()
	s.turnOrigin, s.goalYield = p.Origin, false
	if p.Origin == OriginGoal {
		s.turnText.Reset()
	}
	s.mu.Unlock()
}

// goalYields notes that the running turn, if it is the goal's, is being
// stopped for a message sent now (an interrupt): the person wrote to the
// agent, they did not stop the goal, so it is not paused and goes on
// after the message.
func (s *Session) goalYields() {
	s.mu.Lock()
	if s.running && s.turnOrigin == OriginGoal {
		s.goalYield = true
	}
	s.mu.Unlock()
}

// goalTurnEnded looks at the end of a goal's turn: Paddock's round decides
// what comes next from the reply; the program's goal, where the program
// reports nothing itself, is judged by its reply once it has gone quiet.
func (s *Session) goalTurnEnded(p PromptRecord, stopReason, errText string) {
	if p.Origin != OriginGoal {
		return
	}
	s.mu.Lock()
	text := s.turnText.String()
	var next *SessionGoal
	check := false
	yield := s.goalYield
	s.goalYield = false
	g, changed := s.changeGoalLocked(func(g *SessionGoal) bool {
		if g.State != GoalRunning || g.By == "" {
			return false
		}
		switch {
		case errText != "":
			g.State, g.Reason, g.Note = GoalFailed, GoalReasonError, errText
		case stopReason == acp.StopCancelled && yield:
			// Stopped for the person's message: the round is sent again
			// after it; the program's own goal is the program's to carry on.
			if g.By == GoalByProgram {
				if !s.goalReports {
					s.armGoalTimerLocked(g.Started)
				}
				return false
			}
			n := *g
			next = &n
			return false
		case stopReason == acp.StopCancelled:
			g.State, g.Reason = GoalPaused, GoalReasonCancelled
		case g.By == GoalByProgram:
			if !s.goalReports {
				s.armGoalTimerLocked(g.Started)
			}
			return false
		case goalVerdict(g, text):
			check = holdForCheck(g)
		case g.Round >= g.MaxRounds:
			g.State, g.Reason = GoalPaused, GoalReasonRounds
		default:
			g.Round++
			n := *g
			next = &n
		}
		if g.State == GoalDone || g.State == GoalFailed {
			g.Ended = time.Now().UTC()
		}
		return true
	})
	s.mu.Unlock()
	if !changed {
		if next != nil {
			_ = s.enqueue(PromptRecord{Text: s.goalPrompt(*next, ""), Origin: OriginGoal}, false)
		}
		return
	}
	s.goalChanged()
	if check {
		go s.runGoalCheck(g.Started)
	}
	if next != nil {
		_ = s.enqueue(PromptRecord{Text: s.goalPrompt(*next, ""), Origin: OriginGoal}, false)
	}
}

// goalVerdict ends g as the agent's reply says, by its last line that is
// "GOAL DONE" (done) or "GOAL BLOCKED: why" (failed); false, g left as
// it was, when it says neither.
func goalVerdict(g *SessionGoal, text string) bool {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.Trim(strings.TrimSpace(lines[i]), "*`_")
		switch {
		case l == goalDoneLine || strings.HasPrefix(l, goalDoneLine+":"):
			g.State = GoalDone
			return true
		case l == goalBlockedLine || strings.HasPrefix(l, goalBlockedLine+":"):
			why := strings.TrimSpace(strings.TrimLeft(strings.TrimPrefix(l, goalBlockedLine), ": "))
			g.State, g.Reason, g.Note = GoalFailed, GoalReasonBlocked, why
			return true
		}
	}
	return false
}

// armGoalTimerLocked counts goalQuiet from now; each update of the agent
// counts it again (goalActivityLocked). The caller holds s.mu.
func (s *Session) armGoalTimerLocked(started time.Time) {
	s.goalQuietFrom = time.Now()
	s.rearmGoalTimerLocked(started)
}

// rearmGoalTimerLocked counts goalQuiet again without restarting the
// quiet itself (goalQuietFrom): a wait for background work.
func (s *Session) rearmGoalTimerLocked(started time.Time) {
	s.stopGoalTimerLocked()
	s.goalTimer = time.AfterFunc(goalQuiet, func() { s.goalQuietDone(started) })
}

func (s *Session) stopGoalTimerLocked() {
	if s.goalTimer != nil {
		s.goalTimer.Stop()
		s.goalTimer = nil
	}
}

// goalQuietDone: the program has been quiet since its goal's turn ended
// (and no turn of Paddock's runs): its reply's verdict line ends the goal;
// without one the goal waits for the person (unconfirmed), never done.
func (s *Session) goalQuietDone(started time.Time) {
	s.mu.Lock()
	if s.running || (s.tasksRunningLocked() && time.Since(s.goalQuietFrom) < goalTaskHold) {
		// a turn runs, or work the agent sent to the background (a
		// sub-agent, a command it waits for): counted again after it. A
		// background task that never tells its end (or an agent that
		// waits on it silently) holds the goal at most goalTaskHold: then
		// it waits for the person like any goal without a verdict, rather
		// than showing as running forever while the agent sits idle.
		s.rearmGoalTimerLocked(started)
		s.mu.Unlock()
		return
	}
	s.goalTimer = nil
	check := false
	_, changed := s.changeGoalLocked(func(g *SessionGoal) bool {
		if !g.Started.Equal(started) || g.State != GoalRunning || g.By != GoalByProgram || g.Checking {
			return false
		}
		if !goalVerdict(g, s.turnText.String()) {
			g.State, g.Reason = GoalPaused, GoalReasonUnconfirmed
			return true
		}
		if check = holdForCheck(g); !check {
			g.Ended = time.Now().UTC()
		}
		return true
	})
	s.mu.Unlock()
	if changed {
		s.goalChanged()
	}
	if check {
		go s.runGoalCheck(started)
	}
}

// holdForCheck keeps a goal the agent says is done running while its check
// runs (runGoalCheck); false for a goal without one, or not done.
func holdForCheck(g *SessionGoal) bool {
	if g.State != GoalDone || g.Check == "" {
		return false
	}
	g.State, g.Checking = GoalRunning, true
	return true
}

// runGoalCheck runs the check of the goal started at started, which the
// agent said was done: exit 0 makes it done; otherwise the next round (or
// the program's goal set again) carries the check's last lines, until the
// rounds run out and it pauses (GoalReasonCheck). A goal paused, stopped
// or replaced meanwhile is left as it is.
func (s *Session) runGoalCheck(started time.Time) {
	s.mu.Lock()
	g0 := s.meta.Goal
	if g0 == nil || !g0.Started.Equal(started) || !g0.Checking {
		s.mu.Unlock()
		return
	}
	line, dir := g0.Check, s.meta.Dir
	s.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-s.quit:
			cancel()
		case <-ctx.Done():
		}
	}()
	out, code, err := checkcmd.Run(ctx, dir, line, goalCheckTimeout)
	failed, note := "", ""
	if err != nil || code != 0 {
		failed, note = checkFailed(line, out, code, err)
	}
	s.mu.Lock()
	var next *SessionGoal
	_, changed := s.changeGoalLocked(func(g *SessionGoal) bool {
		if !g.Started.Equal(started) || g.State != GoalRunning || !g.Checking {
			return false
		}
		g.Checking = false
		if failed == "" {
			g.State, g.Ended = GoalDone, time.Now().UTC()
			return true
		}
		g.Checks++
		rounds := g.MaxRounds
		if rounds <= 0 {
			rounds = defaultGoalRounds
		}
		switch {
		case g.By == GoalByPaddock && g.Round >= rounds, g.By == GoalByProgram && g.Checks >= rounds:
			g.State, g.Reason, g.Note = GoalPaused, GoalReasonCheck, note
			return true
		case g.By == GoalByPaddock:
			g.Round++
		}
		n := *g
		next = &n
		return true
	})
	s.mu.Unlock()
	if !changed {
		return
	}
	s.goalChanged()
	if next != nil {
		_ = s.enqueue(PromptRecord{Text: s.goalPrompt(*next, failed), Origin: OriginGoal}, false)
	}
}

// checkFailed says what a failed check printed: for the agent, its last
// lines; for the goal's note, its last line (or why it did not run).
func checkFailed(line, out string, code int, err error) (forAgent, note string) {
	out = strings.TrimSpace(out)
	if ls := strings.Split(out, "\n"); len(ls) > goalCheckLines {
		out = "…\n" + strings.Join(ls[len(ls)-goalCheckLines:], "\n")
	}
	if len(out) > goalCheckChars {
		out = "…" + out[len(out)-goalCheckChars:]
	}
	what := fmt.Sprintf("exited %d", code)
	if err != nil {
		what = err.Error()
	}
	if err != nil {
		note = err.Error()
	} else if out != "" {
		// The command's own last words (the app says it failed).
		note = strings.TrimSpace(out[strings.LastIndexByte(out, '\n')+1:])
		if r := []rune(note); len(r) > 160 {
			note = string(r[:160]) + "…"
		}
	}
	forAgent = "Paddock ran `" + line + "` after your " + goalDoneLine + " and it " + what + "; the goal is not met yet."
	if out != "" {
		forAgent += " Its last lines:\n```\n" + out + "\n```"
	}
	return forAgent, note
}

// How much of a failed check's output the agent is given.
const (
	goalCheckLines = 30
	goalCheckChars = 3000
)

// goalUpdate folds what the agent tells of its goal into the session's: its
// reply while the goal runs, any activity (counts the quiet again), the
// program's own goal_update.
func (s *Session) goalUpdate(u acp.SessionUpdate) {
	switch u.Kind {
	case acp.UpdateCommands:
		has := false
		for _, c := range u.Commands {
			if strings.TrimPrefix(c.Name, "/") == "goal" {
				has = true
			}
		}
		s.mu.Lock()
		s.goalCmd, s.cmdsSeen = has, true
		s.mu.Unlock()
		return
	case acp.UpdateAgentMessage:
		if u.Content != nil {
			s.mu.Lock()
			if g := s.meta.Goal; g != nil && g.State == GoalRunning && (g.By == GoalByProgram || s.running && s.turnOrigin == OriginGoal) {
				// Each message on a line of its own: a program's goal
				// says several (Codex's turns of its own), and the verdict
				// is a line's start.
				var m struct {
					ID string `json:"messageId"`
				}
				_ = json.Unmarshal(u.Raw, &m)
				if s.turnText.Len() > 0 && (s.turnBreak || m.ID != s.turnMsg) {
					s.turnText.WriteString("\n")
				}
				s.turnMsg, s.turnBreak = m.ID, false
				s.turnText.WriteString(u.Content.Text)
			}
			s.mu.Unlock()
		}
	case acp.UpdateToolCall:
		s.mu.Lock()
		s.turnBreak = true // the text after it is another message
		s.mu.Unlock()
	case acp.UpdateGoal:
		s.programGoal(u.Raw)
		return
	}
	s.mu.Lock()
	if s.goalTimer != nil && s.meta.Goal != nil {
		s.armGoalTimerLocked(s.meta.Goal.Started)
	}
	s.mu.Unlock()
}

// programGoal folds the program's goal_update in: its status as the goal's
// state, what it used; none (cleared) while it runs is the program having
// finished it.
func (s *Session) programGoal(raw json.RawMessage) {
	var u struct {
		Goal *acp.Goal `json:"goal"`
	}
	if json.Unmarshal(raw, &u) != nil {
		return
	}
	s.mu.Lock()
	s.goalReports = true
	s.stopGoalTimerLocked()
	if s.meta.Goal == nil && u.Goal != nil && u.Goal.Objective != "" && u.Goal.Status == "active" {
		// Set in the program itself (its /goal typed in its terminal).
		s.meta.Goal = &SessionGoal{Objective: u.Goal.Objective, By: GoalByProgram, State: GoalRunning, Started: time.Now().UTC()}
		s.mu.Unlock()
		s.goalChanged()
		return
	}
	check := false
	g, changed := s.changeGoalLocked(func(g *SessionGoal) bool {
		if g.By != GoalByProgram || (g.State != GoalRunning && g.State != GoalPaused) || g.Checking {
			return false // a check runs: its result decides
		}
		if u.Goal == nil {
			if g.State != GoalRunning {
				return false
			}
			g.State = GoalDone
		} else {
			g.TokensUsed, g.Seconds = u.Goal.TokensUsed, u.Goal.TimeUsed
			switch u.Goal.Status {
			case "active":
				g.State = GoalRunning
			case "paused":
				g.State = GoalPaused
			case "complete":
				g.State = GoalDone
			case "blocked":
				g.State, g.Reason = GoalFailed, GoalReasonBlocked
			case "usageLimited", "budgetLimited", "limited":
				g.State, g.Reason = GoalPaused, GoalReasonLimited
			}
		}
		if check = holdForCheck(g); !check && (g.State == GoalDone || g.State == GoalFailed) {
			g.Ended = time.Now().UTC()
		}
		return true
	})
	s.mu.Unlock()
	if changed {
		s.goalChanged()
	}
	if check {
		go s.runGoalCheck(g.Started)
	}
}

// goalRestarted: a goal that ran when the session last stopped waits for
// the person now (its turns ended with the agent).
func goalRestarted(meta *Meta) {
	if meta.Goal != nil && meta.Goal.State == GoalRunning {
		g := *meta.Goal
		g.State, g.Reason, g.Checking = GoalPaused, GoalReasonRestart, false
		meta.Goal = &g
	}
}
