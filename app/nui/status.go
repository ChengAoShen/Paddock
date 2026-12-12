package nui

import (
	"github.com/egoist/mygo/ui"

	"paddock/app/client"
)

// The one status colour table of the app (INTERFACE.md, 交互模型 7):
// green = running / online, orange = waits for you / connecting, red =
// error, grey = stopped / offline. Every status dot, Status word and Pill
// reads its colours here; pages do not pick status colours themselves.

// Tone is a pill's color (.pill.ok/.warn/.error/.accent, gray otherwise).
type Tone int

const (
	ToneGray Tone = iota
	ToneOK
	ToneWarn
	ToneError
	ToneAccent
	ToneGold
)

// toneLook is one row of the table: a tone's dot, its words' color and
// its pill's background.
type toneLook struct {
	dot, fg, bg func(k *Tokens) ui.Color
}

var toneTable = map[Tone]toneLook{
	ToneGray:   {func(k *Tokens) ui.Color { return k.Gray }, func(k *Tokens) ui.Color { return k.GrayFG }, func(k *Tokens) ui.Color { return k.GrayBG }},
	ToneOK:     {func(k *Tokens) ui.Color { return k.Green }, func(k *Tokens) ui.Color { return k.GreenFG }, func(k *Tokens) ui.Color { return k.GreenBG }},
	ToneWarn:   {func(k *Tokens) ui.Color { return k.Orange }, func(k *Tokens) ui.Color { return k.OrangeFG }, func(k *Tokens) ui.Color { return k.OrangeBG }},
	ToneError:  {func(k *Tokens) ui.Color { return k.Red }, func(k *Tokens) ui.Color { return k.RedFG }, func(k *Tokens) ui.Color { return k.RedBG }},
	ToneAccent: {func(k *Tokens) ui.Color { return k.Accent }, func(k *Tokens) ui.Color { return k.BlueFG }, func(k *Tokens) ui.Color { return k.BlueBG }},
	ToneGold:   {func(k *Tokens) ui.Color { return k.Gold }, func(k *Tokens) ui.Color { return k.GoldFG }, func(k *Tokens) ui.Color { return k.Gold.Alpha(.09) }},
}

func toneOf(t Tone) toneLook {
	if l, ok := toneTable[t]; ok {
		return l
	}
	return toneTable[ToneGray]
}

// ToneDot is a tone's dot color.
func ToneDot(c *ui.Context, t Tone) ui.Color { return toneOf(t).dot(Tok(c)) }

// ToneFG is a tone's text color (a pill's words).
func ToneFG(c *ui.Context, t Tone) ui.Color { return toneOf(t).fg(Tok(c)) }

// ToneBG is a tone's pill background.
func ToneBG(c *ui.Context, t Tone) ui.Color { return toneOf(t).bg(Tok(c)) }

// StatusTone is an agent status's tone.
func StatusTone(s client.Status) Tone {
	switch s {
	case client.StatusRunning, client.StatusStarting:
		return ToneOK
	case client.StatusWaiting:
		return ToneWarn
	case client.StatusError:
		return ToneError
	}
	return ToneGray
}

// DeviceTone is a machine's tone: connecting orange, online green, a
// failure red, plainly offline grey (the device card's nodeStatus says
// the same).
func DeviceTone(d client.Device) Tone {
	switch {
	case d.Status == "connecting":
		return ToneWarn
	case d.Online:
		return ToneOK
	case d.Error != "":
		return ToneError
	}
	return ToneGray
}

// StatusColor is a status's dot color (theme.css's status colors).
func StatusColor(c *ui.Context, s client.Status) ui.Color { return ToneDot(c, StatusTone(s)) }

// StatusLabels are the statuses' words in English (lib.ts statusLabel).
var StatusLabels = map[client.Status]string{
	client.StatusRunning: "Running", client.StatusStarting: "Starting", client.StatusWaiting: "Waiting",
	client.StatusError: "Error", client.StatusDone: "Done", client.StatusIdle: "Idle",
	client.StatusQueued: "Queued", client.StatusStopped: "Stopped",
}

// StatusText is a status's word in the views' language.
func StatusText(s client.Status) string {
	if l, ok := StatusLabels[s]; ok {
		return T(l)
	}
	return string(s)
}

// Dot is a status dot of a size (.dot: 7 by default).
func Dot(c *ui.Context, color ui.Color, size float32) ui.Element {
	return ui.Box(c).Size(size, size).Radius(size / 2).Background(color).Shrink(0)
}

// StatusDot is a status's dot.
func StatusDot(c *ui.Context, s client.Status, size float32) ui.Element {
	if s == client.StatusStopped {
		// A ring, not a filled dot: it is not finished work (Done and Idle
		// are filled gray), it is waiting to be resumed.
		k := Tok(c)
		return ui.Box(c).Size(size, size).Radius(size/2).Border(1.5, k.Text3).Shrink(0).Tooltip(T("Stopped. Resume or send a message to go on."))
	}
	return Dot(c, StatusColor(c, s), size)
}

// Status is a dot and its word, never color alone (ui.tsx's Status).
// label "" says the status's own word. The word is in the text color
// unless the status asks for a look (waiting, error).
func Status(c *ui.Context, s client.Status, label string) ui.Element {
	k := Tok(c)
	if label == "" {
		label = StatusText(s)
	}
	fg := k.Text
	if t := StatusTone(s); t == ToneWarn || t == ToneError {
		fg = ToneFG(c, t)
	}
	return ui.Row(c).Gap(5).Shrink(0).Children(func() {
		d := StatusDot(c, s, 7)
		if StatusTone(s) == ToneOK {
			d.Shadow(0, 0, 0, 3, k.Green.Alpha(.18))
		}
		ui.Text(c, label).FontSize(11.5).FontWeight(550).TextColor(fg).SingleLine()
	})
}

// Pill says a state in its color and words (.pill).
func Pill(c *ui.Context, text string, tone Tone) ui.Element {
	fg, bg := ToneFG(c, tone), ToneBG(c, tone)
	return ui.Row(c).Gap(5).Padding(2, 8).Radius(999).Background(bg).Shrink(0).Children(func() {
		ui.Text(c, text).FontSize(FSXs).FontWeight(600).TextColor(fg).SingleLine()
	})
}
