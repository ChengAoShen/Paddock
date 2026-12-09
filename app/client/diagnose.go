package client

import (
	"context"
	"net/url"
	"strings"
	"time"

	"paddock/internal/applog"
	"paddock/internal/config"
)

// This machine's log on disk and the diagnostics copied from it
// (internal/applog): the setting, its size, and the bundle a person
// pastes into a report.

// LogSetting is whether this machine keeps its log, and how much.
type LogSetting = applog.Setting

// The log's levels.
const (
	LogNormal  = applog.LevelNormal
	LogVerbose = applog.LevelVerbose
)

// logHome is where this process keeps its log: the app's, once started.
func logHome() string {
	if h := applog.Home(); h != "" {
		return h
	}
	return config.Home()
}

// LoadLogSetting is this machine's log setting.
func LoadLogSetting() LogSetting { return applog.LoadSetting(logHome()) }

// SaveLogSetting keeps s; the log follows it at once.
func SaveLogSetting(s LogSetting) error { return applog.SaveSetting(logHome(), s) }

// LogDir is the log's folder.
func LogDir() string { return applog.Dir(logHome()) }

// LogSize is how much the log takes on disk, in words ("1.2 MB").
func LogSize() string {
	n, _ := applog.Size(logHome())
	return applog.HumanSize(n)
}

// Diagnoser is a source whose agentd gives its machine's diagnostics:
// this machine's for "live", the Hub's for "hub" (full permission).
type Diagnoser interface {
	Diagnose(ctx context.Context, session string) (string, error)
}

// Diagnose is GET /v1/diagnose: the machine's diagnostics as text.
func (a *Agentd) Diagnose(ctx context.Context, session string) (string, error) {
	p := "/v1/diagnose"
	if session != "" {
		p += "?session=" + url.QueryEscape(session)
	}
	var out string
	err := a.do(ctx, "GET", p, nil, &out)
	return out, err
}

func (l *Live) Diagnose(ctx context.Context, session string) (string, error) {
	return l.agentd.Diagnose(ctx, session)
}

// HubNote is the line a bundle of a machine whose Hub is another has.
const HubNote = "The Hub is another machine: this is this machine's part. Copy the Hub's diagnostics too (on the Hub: Settings › Diagnostics), or get them here with full permission."

// Diagnostics is this machine's diagnostics to copy, for the app of
// version, with conversation session's events when it is not "": from
// this machine's agentd when it runs one (the Hub; a machine joined to
// one, as its node), else from the log alone (a device, a phone).
func Diagnostics(ctx context.Context, src Source, version, session string) string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	role := "this machine is the Hub"
	var mine Diagnoser
	switch d, ok := src.(Diagnoser); {
	case src.Kind() == "mock":
		role = "the sample (nothing runs)"
	case src.Kind() == "live" && ok:
		mine = d
	default:
		role = "a device of a Hub on another machine"
		mine = &Agentd{Base: DefaultAgentd} // a machine joined to the Hub runs its own
	}
	var text string
	if mine != nil {
		if t, err := mine.Diagnose(ctx, session); err == nil {
			text = t
			if src.Kind() == "hub" {
				role = "joined to a Hub on another machine, running agents for it"
			}
		}
	}
	head := []string{"Paddock " + version + " (app)", "Role: " + role}
	if src.Kind() == "hub" {
		head = append(head, HubNote)
	}
	if text != "" {
		return withHead(text, head)
	}
	return applog.Bundle(logHome(), applog.Facts{Head: head}, time.Now())
}

// HubDiagnostics are the Hub's own, asked over the link (full permission).
func HubDiagnostics(ctx context.Context, src Source, session string) (string, error) {
	d, ok := src.(Diagnoser)
	if !ok || src.Kind() != "hub" {
		return "", ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	text, err := d.Diagnose(ctx, session)
	if err != nil {
		return "", err
	}
	return withHead(text, []string{"From the Hub"}), nil
}

// withHead puts head under a bundle's first line.
func withHead(text string, head []string) string {
	first, rest, _ := strings.Cut(text, "\n")
	return first + "\n" + applog.Redact(strings.Join(head, "\n")) + "\n" + rest
}
