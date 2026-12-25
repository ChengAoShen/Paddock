package nui

import (
	"github.com/egoist/mygo/style"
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
	dot, fg, bg func(k *Tokens) style.Color
}

var toneTable = map[Tone]toneLook{
	ToneGray:   {func(k *Tokens) style.Color { return k.Gray }, func(k *Tokens) style.Color { return k.GrayFG }, func(k *Tokens) style.Color { return k.GrayBG }},
	ToneOK:     {func(k *Tokens) style.Color { return k.Green }, func(k *Tokens) style.Color { return k.GreenFG }, func(k *Tokens) style.Color { return k.GreenBG }},
	ToneWarn:   {func(k *Tokens) style.Color { return k.Orange }, func(k *Tokens) style.Color { return k.OrangeFG }, func(k *Tokens) style.Color { return k.OrangeBG }},
	ToneError:  {func(k *Tokens) style.Color { return k.Red }, func(k *Tokens) style.Color { return k.RedFG }, func(k *Tokens) style.Color { return k.RedBG }},
	ToneAccent: {func(k *Tokens) style.Color { return k.Accent }, func(k *Tokens) style.Color { return k.BlueFG }, func(k *Tokens) style.Color { return k.BlueBG }},
	ToneGold:   {func(k *Tokens) style.Color { return k.Gold }, func(k *Tokens) style.Color { return k.GoldFG }, func(k *Tokens) style.Color { return k.Gold.Alpha(.09) }},
}

func toneOf(t Tone) toneLook {
	if l, ok := toneTable[t]; ok {
		return l
	}
	return toneTable[ToneGray]
}

// ToneDot is a tone's dot color.
func ToneDot(t Tone) style.Color { return toneOf(t).dot(Tok()) }

// ToneFG is a tone's text color (a pill's words).
func ToneFG(t Tone) style.Color { return toneOf(t).fg(Tok()) }

// ToneBG is a tone's pill background.
func ToneBG(t Tone) style.Color { return toneOf(t).bg(Tok()) }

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
func StatusColor(s client.Status) style.Color { return ToneDot(StatusTone(s)) }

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
func Dot(color style.Color, size float32) ui.Element {
	return ui.Box().Style(style.Width(size), style.Height(size), style.Radius(size/2), style.Background(color), style.NoShrink(true))
}

// StatusDot is a status's mark (statemark.go), nothing for an idle one.
func StatusDot(s client.Status, size float32) ui.Element {
	return StateMark(MarkOfStatus(s), size)
}

// Status is a dot and its word, never color alone (ui.tsx's Status).
// label "" says the status's own word. The word is in the text color
// unless the status asks for a look (waiting, error). A status that
// changes in place is a DynamicOn of it.
func Status(s client.Status, label string) ui.Element {
	if label == "" {
		label = StatusText(s)
	}
	fg := tokens.Text
	if t := StatusTone(s); t == ToneWarn || t == ToneError {
		fg = ToneFG(t)
	}
	return ui.Row().Style(style.Gap(5), style.NoShrink(true)).Children(func() {
		if m := MarkOfStatus(s); m != MarkNone {
			StateMark(m, 7)
		}
		ui.Text(label).Style(statusWord, style.TextColor(fg))
	})
}

var statusWord = style.Of(style.FontSize(11.5), style.FontWeight(550), style.SingleLine(true))

// Presence is a machine's or a link's state, a still dot and its word. It
// is not an agent's: online is no work, so nothing turns.
func Presence(t Tone, label string) ui.Element {
	k := Tok()
	fg := k.Text2
	if t == ToneWarn || t == ToneError {
		fg = ToneFG(t)
	}
	return ui.Row().Style(style.Gap(6), style.Align(style.Center), style.NoShrink(true)).Children(func() {
		Dot(ToneDot(t), 7)
		ui.Text(label).Style(style.FontSize(11.5), style.FontWeight(550), style.TextColor(fg), style.SingleLine(true))
	})
}

// Pill says a state in its color and words (.pill).
func Pill(text string, tone Tone) ui.Element {
	fg, bg := ToneFG(tone), ToneBG(tone)
	return ui.Row().Style(style.Gap(5), style.Padding(2, 8), style.Radius(999), style.Background(bg), style.NoShrink(true)).Children(func() {
		ui.Text(text).Style(style.FontSize(FSXs), style.FontWeight(600), style.TextColor(fg), style.SingleLine(true))
	})
}
