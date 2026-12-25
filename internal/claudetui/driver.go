package claudetui

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// how long Claude Code may take to show its prompt, a pasted message to
// show in it, and a sent one to reach its transcript
var (
	ReadyWait = 45 * time.Second
	PasteWait = 10 * time.Second
	SentWait  = 3 * time.Second
	// KeySettle is the pause before keys Claude Code's input must be
	// ready for: twice it after the prompt shows and before a command's
	// Enter, once it before a message's Enter. Tests on a fake shorten it.
	KeySettle = 150 * time.Millisecond
)

// ---- getting to the prompt ----

var (
	trustNo   = regexp.MustCompile(`❯\s*(?:\d\.\s*)?No,\s*exit`)
	trustYes  = regexp.MustCompile(`❯\s*(?:\d\.\s*)?Yes,\s*I trust`)
	noRow     = regexp.MustCompile(`No,\s*exit`)
	trustRow  = regexp.MustCompile(`Yes,\s*I trust`)
	signIn    = regexp.MustCompile(`Select login method|Log in with your Claude account|claude\.ai/oauth/authorize`)
	firstRun  = regexp.MustCompile(`Security notes:.*Press Enter to continue`)
	termSetup = regexp.MustCompile(`terminal setup\?.*Esc to skip`)
	// a rule of the prompt's; one taller than its room says how much is out
	// of sight in it ("─── ↑ 726 more ───…")
	promptRow = regexp.MustCompile(`^\s*(?:─+ [↑↓] \d+ more )?─{20,}\s*$`)
	// the footer of a question Claude Code draws in place of its prompt
	// (question.go): the person answers it, never Paddock
	askFoot = regexp.MustCompile(`(?i)enter to (?:confirm|select)|esc to (?:decline|cancel)|↑/↓ to (?:choose|select)|not answered yet`)
)

const (
	trustAsk  = "trust this folder"
	chromeAsk = "keep browser tools off"
	themeAsk  = "Choose the text style"
	// the most a dialog draws under its option rows, and under its heading
	dialogFoot  = 160
	dialogBody  = 1500
	trustSettle = 300 * time.Millisecond
)

// tailAfter is how many characters of words follow byte offset end.
func tailAfter(words string, end int) int { return utf8.RuneCountInString(words[end:]) }

// optionDialog is whether words end on a question whose option rows have
// only its footer under them and its words ask near (magpie's
// tuidrive.Dialog.Options): the same words further up are history.
func optionDialog(words, ask string, rows ...*regexp.Regexp) bool {
	start, end := len(words), -1
	for _, re := range rows {
		m := re.FindAllStringIndex(words, -1)
		if len(m) == 0 {
			return false
		}
		start, end = min(start, m[len(m)-1][0]), max(end, m[len(m)-1][1])
	}
	if tailAfter(words, end) > dialogFoot {
		return false
	}
	h := strings.LastIndex(words, ask)
	return h >= 0 && (h >= start || tailAfter(words[:start], h) <= dialogBody)
}

func headingDialog(words, ask string) bool {
	h := strings.LastIndex(words, ask)
	return h >= 0 && tailAfter(words, h+len(ask)) <= dialogBody
}

func lastMatchNear(re *regexp.Regexp, words string, n int) bool {
	m := re.FindAllStringIndex(words, -1)
	return len(m) > 0 && tailAfter(words, m[len(m)-1][1]) <= n
}

func lastAt(re *regexp.Regexp, p string) int {
	m := re.FindAllStringIndex(p, -1)
	if len(m) == 0 {
		return -1
	}
	return m[len(m)-1][0]
}

// prompt is the prompt as the screen shows it: the rows between the
// screen's last two rules, words one space apart.
func (d *Driver) Prompt() string {
	rows := strings.Split(d.T.Now(), "\n")
	end := -1
	for i := len(rows) - 1; i >= 0; i-- {
		if !promptRow.MatchString(rows[i]) {
			continue
		}
		if end < 0 {
			end = i
			continue
		}
		return strings.Join(strings.Fields(strings.Join(rows[i+1:end], " ")), " ")
	}
	return ""
}

// Asking is whether the screen as it stands ends on a question Claude Code
// asks instead of its prompt, its footer under the screen's last rule (the
// prompt's footer is its mode and hints): "Make auto mode your default
// permission mode?", drawn once per config folder when its first message
// is typed or a moment after the prompt shows (2.1.348), which
// organization to use, whether to move the history. A message pasted
// meanwhile goes to the question, not the prompt; nothing is.
func (d *Driver) Asking() bool {
	rows := strings.Split(strings.TrimRight(d.T.Now(), " \n"), "\n")
	from := max(0, len(rows)-12)
	for i := len(rows) - 1; i >= from; i-- {
		if promptRow.MatchString(rows[i]) {
			from = i + 1
			break
		}
	}
	return askFoot.MatchString(strings.Join(rows[from:], " "))
}

func (d *Driver) toolsListed() bool {
	if d.Listed == nil {
		return true
	}
	select {
	case <-d.Listed:
		return true
	default:
		return false
	}
}

// ready waits for Claude Code's prompt and for it to have listed the
// run's tools (magpie's ready): a message sent before is answered without
// them. The trust question is about Paddock's own work folder and is
// answered yes; the first-run screens are gone through as a person would.
// Any other question Claude Code shows is the person's: it is left on the
// screen and returned (a *QuestionError) once it has stayed QuestionSettle.
func (d *Driver) Ready(ctx context.Context) error {
	deadline := time.After(ReadyWait)
	var yesAt, downAt, promptAt, askAt time.Time
	shownAt := map[string]time.Time{}
	pressed := map[string]int{}
	answered := 0
	prompted := false
	onboard := func(screen, key string) error {
		if shownAt[screen].IsZero() {
			shownAt[screen] = time.Now()
		}
		if time.Since(shownAt[screen]) < trustSettle {
			return nil
		}
		if pressed[screen] >= 3 {
			return fmt.Errorf("Claude Code's interactive mode stays on its first-run screens; run Claude Code once in a terminal and go through them: %s", d.T.LastScreen())
		}
		pressed[screen]++
		delete(shownAt, screen)
		d.T.ClearScreen()
		return d.T.Keys(key)
	}
	for {
		seen := d.T.Seen()
		words := strings.Join(strings.Fields(seen), " ")
		asking := d.Asking()
		atPrompt := strings.HasPrefix(d.Prompt(), "❯") && !asking
		if !asking {
			askAt = time.Time{}
		}
		switch {
		case atPrompt:
		case signIn.MatchString(seen) && lastMatchNear(signIn, words, dialogBody):
			return fmt.Errorf("Claude Code's interactive mode asks to sign in: %s", d.T.LastScreen())
		case lastMatchNear(firstRun, words, dialogFoot):
			if err := onboard("notes", "\r"); err != nil {
				return err
			}
		case lastMatchNear(termSetup, words, dialogFoot):
			if err := onboard("terminal", "\x1b"); err != nil {
				return err
			}
		case optionDialog(words, trustAsk, noRow, trustRow) && answered < 3:
			// the choice is the last drawn after ❯, "No, exit" at first: Enter
			// goes only to a Yes drawn trustSettle ago and not drawn over
			no, yes := lastAt(trustNo, seen), lastAt(trustYes, seen)
			switch {
			case yes > no:
				if yesAt.IsZero() {
					yesAt = time.Now()
				}
				if time.Since(yesAt) >= trustSettle {
					answered++
					yesAt = time.Time{}
					d.T.ClearScreen()
					_ = d.T.Keys("\r")
				}
			case no >= 0:
				yesAt = time.Time{}
				if time.Since(downAt) >= time.Second {
					downAt = time.Now()
					_ = d.T.Keys("\x1b[B")
				}
			}
		case headingDialog(words, chromeAsk):
			if err := onboard("chrome", "\x1b"); err != nil {
				return err
			}
		case headingDialog(words, themeAsk):
			if err := onboard("theme", "\r"); err != nil {
				return err
			}
		case asking:
			// the person's to answer: nothing is pressed
			if askAt.IsZero() {
				askAt = time.Now()
			} else if time.Since(askAt) >= QuestionSettle {
				return &QuestionError{Text: d.QuestionText()}
			}
		case strings.Contains(seen, "❯ ") && !strings.Contains(words, "No, exit") && !asking:
			atPrompt = true
		}
		if !atPrompt {
			promptAt = time.Time{}
		} else if d.toolsListed() {
			// a moment for its input to be listened to, and the prompt
			// still drawn after it: a question can open over it just
			// after it shows (an offer, 20ms later on 2.1.348)
			if promptAt.IsZero() {
				promptAt = time.Now()
			}
			if time.Since(promptAt) >= 2*KeySettle {
				return nil
			}
		} else {
			prompted = true
		}
		wait := 200 * time.Millisecond
		if !promptAt.IsZero() {
			wait = 2*KeySettle - time.Since(promptAt)
		}
		select {
		case <-d.T.Changed():
		case <-time.After(wait):
		case <-d.T.Exited():
			return fmt.Errorf("Claude Code's interactive mode ended as it started (%v): %s", d.T.Exit(), d.T.LastScreen())
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline:
			if prompted {
				return fmt.Errorf("Claude Code showed its prompt but hadn't listed Paddock's tools in %s", ReadyWait)
			}
			if d.Asking() {
				return &QuestionError{Text: d.QuestionText()}
			}
			return fmt.Errorf("Claude Code showed no prompt in %s: %s", ReadyWait, d.T.LastScreen())
		}
	}
}

// piece is a part of a user message as it is pasted: words, or the path
type Piece struct{ Text, Image string }

// ImageTypes are the images Claude Code's prompt takes, by their file's
// extension (magpie's imageTypes).
var ImageTypes = map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

// pieces is a user message as it is pasted (magpie's userPieces): its
// text blocks one after another, each image block written to a file of
// its own in the run's folder. A block of another kind can't be pasted:
// the bridge sends only text and images (pastable).
func (d *Driver) Pieces(content []UserBlock) ([]Piece, error) {
	var out []Piece
	var b strings.Builder
	for _, c := range content {
		switch c.Type {
		case "text":
			if c.Text == "" {
				continue
			}
			if b.Len() > 0 || len(out) > 0 {
				b.WriteString("\n\n")
			}
			b.WriteString(c.Text)
		case "image":
			path, err := d.writeImage(c.Source.Type, c.Source.MediaType, c.Source.Data)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", ImageNotTaken, err)
			}
			if b.Len() > 0 {
				b.WriteString("\n\n")
				out = append(out, Piece{Text: b.String()})
				b.Reset()
			}
			out = append(out, Piece{Image: path})
		default:
			return nil, fmt.Errorf("a %s block can't be typed into Claude Code's interactive mode", c.Type)
		}
	}
	if b.Len() > 0 || len(out) == 0 {
		out = append(out, Piece{Text: b.String()})
	}
	return out, nil
}

// userBlock is a block of a user message the bridge sends.
type UserBlock struct {
	Type   string `json:"type"`
	Text   string `json:"text"`
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

// writeImage writes an image block's bytes to a file of its own in the
// run's folder, named for its type, and returns its path.
func (d *Driver) writeImage(source, mediaType, data string) (string, error) {
	if source != "base64" {
		return "", fmt.Errorf("an image by %s", source)
	}
	b, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", fmt.Errorf("an image's data: %w", err)
	}
	ext, ok := ImageTypes[mediaType]
	if !ok {
		return "", fmt.Errorf("a %s image", mediaType)
	}
	if d.Images == "" {
		return "", errors.New("the run has no folder for images")
	}
	// made again if gone (a sweep of day-old run folders can take it)
	if err := os.MkdirAll(d.Images, 0o700); err != nil {
		return "", err
	}
	d.imgMu.Lock()
	defer d.imgMu.Unlock()
	d.nimages++
	path := filepath.Join(d.Images, fmt.Sprintf("image-%d%s", d.nimages, ext))
	d.pasted = append(d.pasted, path)
	return path, os.WriteFile(path, b, 0o600)
}

// dropImages removes the images pasted: once their message is in the
// transcript Claude Code has them.
func (d *Driver) DropImages() {
	d.imgMu.Lock()
	defer d.imgMu.Unlock()
	for _, f := range d.pasted {
		_ = os.Remove(f)
	}
	d.pasted = nil
}

// send pastes a message's pieces into the prompt, each once the prompt
// shows the one before (an image as "[Image #n]"), and presses Enter,
// again while the message hasn't reached the transcript: an Enter that
// lands while the paste is still being taken in is part of it (magpie's
// send).
func (d *Driver) Send(pieces []Piece) error {
	if err := d.toPrompt(); err != nil {
		return err
	}
	before := d.Sent.N()
	marker, size := 0, 0
	texts := make([]string, len(pieces))
	for i, pc := range pieces {
		size += len(pc.Text)
		if pc.Image == "" {
			texts[i] = pasteable(pc.Text)
		}
	}
	if len(pieces) == 1 && pieces[0].Image == "" && strings.TrimSpace(texts[0]) == "" {
		texts[0] = "."
	}
	splits := splitTexts(texts)
	for i, pc := range pieces {
		var err error
		if pc.Image != "" {
			if marker, err = d.pasteImage(pc.Image, marker); err != nil {
				return err
			}
			continue
		}
		if marker, err = d.typeText(splits[i], marker); err != nil {
			return err
		}
	}
	time.Sleep(KeySettle)
	for try := 0; try < sentTries(size); try++ {
		if err := d.T.Keys("\r"); err != nil {
			return err
		}
		by := time.After(SentWait)
	wait:
		for {
			sent := d.Sent.N() > before
			if sent {
				return nil
			}
			select {
			case <-d.Sent.Changed():
			case <-by:
				break wait
			case <-d.T.Exited():
				return fmt.Errorf("Claude Code ended (%v): %s", d.T.Exit(), d.T.LastScreen())
			}
		}
	}
	return fmt.Errorf("%s: %s", MessageNotTaken, d.T.LastScreen())
}

// toPrompt waits while Claude Code shows a question in place of its
// prompt (Asking): one that stays QuestionSettle is the person's, and
// returned (a *QuestionError) with nothing pressed. A message typed into a
// question would be lost, and an Enter would answer it.
func (d *Driver) toPrompt() error {
	var askAt time.Time
	for {
		if !d.Asking() {
			return nil
		}
		if askAt.IsZero() {
			askAt = time.Now()
		} else if time.Since(askAt) >= QuestionSettle {
			return &QuestionError{Text: d.QuestionText()}
		}
		select {
		case <-d.T.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-d.T.Exited():
			return fmt.Errorf("Claude Code ended (%v): %s", d.T.Exit(), d.T.LastScreen())
		}
	}
}

// sentTries is how many Enters send presses, SentWait apart, before a
// message of n bytes is taken as not sent (magpie's sentTries): 15 (45s)
// and one more for every 24KB. A long paste is taken in slowly, and an
// Enter that lands meanwhile is part of it: four Enters, 12s whatever the
// size, ran out on a 256KB whole-conversation paste (magpie #6126).
func sentTries(n int) int { return 15 + n/(24<<10) }

// pasteable is text a paste can carry (magpie's pasteable and pasteClean):
// no control characters or bidi marks, lines ended by \n, and not opening
// with what the prompt takes as a command (/), a shell line (!), a memory
// (#) or a background task (&).
func pasteable(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.Map(func(r rune) rune {
		switch {
		case r == '\r', r == 0x2028, r == 0x2029:
			return '\n'
		case r == '\n', r == '\t':
			return r
		case r < 0x20, 0x7f <= r && r <= 0x9f, r == 0x061c, r == 0x200e, r == 0x200f,
			0x202a <= r && r <= 0x202e, 0x2066 <= r && r <= 0x2069:
			return -1
		}
		return r
	}, text)
	if t := strings.TrimLeft(text, " \t\n"); t != "" && strings.ContainsRune("/!#&", rune(t[0])) {
		text = "\n" + t
	}
	return text
}

// A paste Claude Code takes as typed words: at most partUnits UTF-16 units
// (a tab four) and partBreaks line breaks, partBytes with its marks. A
// longer paste is held as "[Pasted text #n]" and sent to the model as
// pasted material, not the user's words (magpie's parts, FremontDango).
const (
	partUnits  = 780
	partBreaks = 2
	partBytes  = 1000
)

// typedHead and typedTail bound how much of a message is typed at its
// start and end; past them the middle goes as one paste, as typing costs
// the square of the size (magpie's typedSplit).
var (
	typedHead      = 64 << 10
	typedTail      = 192 << 10
	typedHeadParts = 500
	typedTailParts = 1500
)

var imageEnd = regexp.MustCompile(`(?i)\.(?:png|jpe?g|gif|webp)["']?(?:[ \t\n]|$)`)

// parts is text cut into pastes Claude Code takes as typed: cut after a
// line break, else a space, else between characters, never leaving a line
// that ends naming an image file (Claude Code tries such a line as one).
func parts(text string) []string {
	cuts := map[int]bool{}
	for _, m := range imageEnd.FindAllStringIndex(text, -1) {
		cuts[m[0]+1] = true
	}
	var out []string
	for start := 0; start < len(text); {
		units, size, breaks := 0, 0, 0
		line, space := -1, -1
		end := len(text)
		for i := start; i < len(text); {
			if i > start && cuts[i] {
				end = i
				break
			}
			r, n := utf8.DecodeRuneInString(text[i:])
			u := 1
			if r >= 0x10000 {
				u = 2
			}
			if r == '\t' {
				u = 4
			}
			if r == '\n' && breaks == partBreaks {
				end = i
				break
			}
			if units+u > partUnits || size+n > partBytes {
				switch {
				case line > start:
					end = line
				case space > start:
					end = space
				default:
					end = charEnd(text, start, i)
				}
				break
			}
			units, size = units+u, size+n
			i += n
			switch r {
			case '\n':
				breaks++
				line = i
			case ' ', '\t':
				space = i
			}
		}
		out = append(out, text[start:end])
		start = end
	}
	return out
}

// charEnd steps a cut back past marks that join what follows to what
// comes before, so a character drawn as one isn't cut in two.
func charEnd(text string, start, i int) int {
	for end := i; end > start; {
		r, _ := utf8.DecodeRuneInString(text[end:])
		pr, n := utf8.DecodeLastRuneInString(text[:end])
		if !unicode.In(r, unicode.Mn, unicode.Me, unicode.Cf) && !unicode.In(pr, unicode.Cf) {
			return end
		}
		end -= n
	}
	return i
}

// typedSplit is how much of a message, all its texts' parts one after
// another, is typed at its start and at its end: the parts before head and
// from tail on. What is between goes as pastes (typeText).
func typedSplit(ps []string) (head, tail int) {
	n := 0
	for head < len(ps) && head < typedHeadParts && n+len(ps[head]) <= typedHead {
		n += len(ps[head])
		head++
	}
	tail, n = len(ps), 0
	for tail > head && len(ps)-tail < typedTailParts && n+len(ps[tail-1]) <= typedTail {
		tail--
		n += len(ps[tail])
	}
	return head, tail
}

// split is one text of a message: the parts typed, a middle that goes as
// one paste, and the parts typed after it.
type split struct {
	head   []string
	middle string
	tail   []string
}

// splitTexts splits a message's texts, the bounds of what is typed being
// the whole message's: a conversation with images in it is told in a text
// between every two of them, and with bounds of its own each was typed
// whole, 2 MB of a long conversation, which took Claude Code's prompt
// longer than any agent waits.
func splitTexts(texts []string) []split {
	var all []string
	at := make([]int, len(texts)+1)
	for i, t := range texts {
		all = append(all, parts(t)...)
		at[i+1] = len(all)
	}
	head, tail := typedSplit(all)
	out := make([]split, len(texts))
	for i := range texts {
		from, to := at[i], at[i+1]
		h, t := min(max(head, from), to), min(max(tail, from), to)
		out[i] = split{all[from:h], strings.Join(all[h:t], ""), all[t:to]}
	}
	return out
}

// typeText types a text of a message: its parts, each a bracketed paste, a
// huge middle as one paste, waiting for the prompt to show the end of
// each. after is the number of the last "[Pasted text #n]" or "[Image #n]"
// the prompt shows (Claude Code numbers both alike); it returns the one it
// shows now.
func (d *Driver) typeText(sp split, after int) (int, error) {
	write := func(ps []string) error {
		for i, s := range ps {
			if i == len(ps)-1 {
				d.T.ClearScreen()
			}
			if err := d.T.Keys("\x1b[200~" + s + "\x1b[201~"); err != nil {
				return err
			}
		}
		return nil
	}
	typed := func(ps []string) error {
		if len(ps) == 0 {
			return nil
		}
		if err := write(ps); err != nil {
			return err
		}
		text := strings.Join(ps, "")
		var err error
		after, err = d.shown(text, after, typedWait(len(text)))
		return err
	}
	if sp.middle == "" {
		return after, typed(append(sp.head[:len(sp.head):len(sp.head)], sp.tail...))
	}
	if err := write(sp.head); err != nil {
		return after, err
	}
	d.T.ClearScreen()
	if err := d.T.Keys("\x1b[200~" + sp.middle + "\x1b[201~"); err != nil {
		return after, err
	}
	wait := typedWait(len(strings.Join(sp.head, ""))) + time.Duration(len(sp.middle)/(64<<10))*time.Second
	after, err := d.shown(sp.middle, after, wait)
	if err != nil {
		return after, err
	}
	err = typed(sp.tail)
	return after, err
}

// ImageNotTaken begins the error a turn ends in when an image pasted into
// the prompt as its path wasn't taken as an image: the bridge runs the
// turn again as -p (Bridge.Serve), sent the image itself.
const ImageNotTaken = "Claude Code did not take an image pasted as its path"

// MessageNotTaken begins the error a turn ends in when Claude Code's
// prompt didn't send the message pasted into it: the bridge runs that turn
// again as -p, sent it whole (magpie's messageUntaken, Unpastable).
const MessageNotTaken = "Claude Code did not take the message"

var imageShown = regexp.MustCompile(`\[Image #(\d+)\]`)

// pasteImage pastes an image file's path, bracketed, and waits for the
// prompt to show it taken as an image numbered past after (magpie's
// pasteImage): Claude Code reads a pasted path naming an image file as
// that image. It returns the number shown.
func (d *Driver) pasteImage(path string, after int) (int, error) {
	d.T.ClearScreen()
	if err := d.T.Keys("\x1b[200~" + path + "\x1b[201~"); err != nil {
		return after, err
	}
	by := time.After(PasteWait)
	for {
		for _, m := range imageShown.FindAllStringSubmatch(d.T.Plain()+" "+d.Prompt(), -1) {
			if n, _ := strconv.Atoi(m[1]); n > after {
				return n, nil
			}
		}
		select {
		case <-d.T.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-by:
			return after, fmt.Errorf("%s: %s", ImageNotTaken, d.T.LastScreen())
		case <-d.T.Exited():
			return after, fmt.Errorf("Claude Code ended (%v): %s", d.T.Exit(), d.T.LastScreen())
		}
	}
}

func typedWait(n int) time.Duration { return PasteWait + time.Duration(n/(16<<10))*time.Second }

var (
	textShown = regexp.MustCompile(`\[Pasted text #(\d+)`)
	textLast  = regexp.MustCompile(`\[Pasted text #(\d+) \+\d+ lines\]$`)
)

// shown waits, up to wait, for the prompt to show pasted text: its last
// words, or "[Pasted text #n" numbered past after. It goes on when it
// still doesn't, as magpie's does.
func (d *Driver) shown(text string, after int, wait time.Duration) (int, error) {
	tail := strings.TrimSpace(text)
	if i := strings.LastIndexByte(tail, '\n'); i >= 0 {
		tail = strings.TrimSpace(tail[i+1:])
	}
	if r := []rune(tail); len(r) > 16 {
		tail = string(r[len(r)-16:])
	}
	words := strings.Join(strings.Fields(tail), " ")
	by := time.After(wait)
	for {
		plain := d.T.Plain()
		for _, m := range textShown.FindAllStringSubmatch(plain, -1) {
			if n, _ := strconv.Atoi(m[1]); n > after {
				return n, nil
			}
		}
		if words == "" || strings.Contains(strings.Join(strings.Fields(plain), " "), words) {
			return after, nil
		}
		on := d.Prompt()
		if m := textLast.FindStringSubmatch(on); m != nil {
			if n, _ := strconv.Atoi(m[1]); n > after {
				return n, nil
			}
		}
		if strings.HasSuffix(on, words) {
			return after, nil
		}
		select {
		case <-d.T.Changed():
		case <-time.After(100 * time.Millisecond):
		case <-by:
			return after, nil
		case <-d.T.Exited():
			return 0, fmt.Errorf("Claude Code ended (%v): %s", d.T.Exit(), d.T.LastScreen())
		}
	}
}

// Queue types a message into the prompt while Claude Code works and
// presses Enter: Claude Code holds it and reads it at its next chance
// (between tool calls, or as the next turn), so it reaches the transcript
// only then, and Send's wait would not end. held says Claude Code took it
// (Held); an Enter that landed in the paste is pressed again, only while
// the words still stand in the prompt.
func (d *Driver) Queue(ctx context.Context, pieces []Piece, held func() bool) error {
	if err := d.toPrompt(); err != nil {
		return err
	}
	marker := 0
	texts := make([]string, len(pieces))
	for i, pc := range pieces {
		if pc.Image == "" {
			texts[i] = pasteable(pc.Text)
		}
	}
	splits := splitTexts(texts)
	for i, pc := range pieces {
		var err error
		if pc.Image != "" {
			marker, err = d.pasteImage(pc.Image, marker)
		} else {
			marker, err = d.typeText(splits[i], marker)
		}
		if err != nil {
			return err
		}
	}
	time.Sleep(KeySettle)
	for try := 0; try < queueTries; try++ {
		if try == 0 || strings.TrimSpace(d.Prompt()) != "" {
			if err := d.T.Keys("\r"); err != nil {
				return err
			}
		}
		for end := time.Now().Add(SentWait); time.Now().Before(end); {
			if held() {
				return nil
			}
			select {
			case <-time.After(20 * time.Millisecond):
			case <-ctx.Done():
				return ctx.Err()
			case <-d.T.Exited():
				return fmt.Errorf("Claude Code ended (%v): %s", d.T.Exit(), d.T.LastScreen())
			}
		}
	}
	return errors.New(MessageNotTaken)
}

// queueTries is how many times Queue waits, SentWait each, for Claude Code
// to hold a message.
const queueTries = 3

// Command types a slash command as keys, not as a paste (a paste opening
// with "/" is sent as words), and presses Enter.
func (d *Driver) Command(line string) error {
	if err := d.T.Keys(line); err != nil {
		return err
	}
	time.Sleep(2 * KeySettle)
	return d.T.Keys("\r")
}
