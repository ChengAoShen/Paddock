//go:build !ios && !android

package main

import (
	"context"
	"fmt"
	"time"

	"github.com/egoist/mygo"

	"paddock/internal/agentd"
	"paddock/internal/hubserve"
)

// Quitting the app stops what it hosts: the agents of this machine's
// agentd (when the app runs it) and the Hub its other devices reach. With
// either in use, ⌘Q (the menu's, the Dock's, the tray's) first asks, says
// what will stop, and offers to keep it all running in the background
// (the window closes; the menu bar icon stays). Closing the window never
// stops anything. The system ending the session is not asked.

// startsInBackground reports whether the system opened the app at login
// (Open at Login, the menu bar icon's menu): its window stays closed, the
// Hub and the agents run, the menu bar icon shows them.
func startsInBackground() bool { return mygo.App.WasOpenedAtLogin() }

// quitStops is what quitting stops now: agents running here and devices
// connected to the Hub hosted here.
func quitStops() (agents, devices int) {
	if localSvc != nil && localSvc.Agentd {
		ctx, cancel := context.WithTimeout(context.Background(), 700*time.Millisecond)
		agents, _ = hubserve.RunningAgents(ctx, agentd.DefaultListen)
		cancel()
	}
	return agents, len(liveSessions())
}

// quitText is the question's detail: what stops.
func quitText(agents, devices int) string {
	var s string
	switch {
	case agents > 0 && devices > 0:
		s = fmt.Sprintf(tr("%s on this machine will stop, and %s will lose the Hub.", "本机的 %s会停止，已连接的 %s会连不上 Hub。"), nAgents(agents), nDevices(devices))
	case agents > 0:
		s = fmt.Sprintf(tr("%s on this machine will stop.", "本机的 %s会停止。"), nAgents(agents))
	default:
		s = fmt.Sprintf(tr("%s will lose the Hub.", "已连接的 %s会连不上 Hub。"), nDevices(devices))
	}
	return s + " " + tr("Keep running in the background to leave them going; Paddock stays in the menu bar.", "选“在后台继续运行”可以让它们继续，Paddock 留在菜单栏。")
}

// askBeforeQuit installs the question.
func askBeforeQuit(d *desktopShell) {
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		if e.SessionEnding || quitAsked.Load() {
			return
		}
		agents, devices := quitStops()
		if agents == 0 && devices == 0 {
			return
		}
		e.PreventDefault()
		go func() {
			r, err := mygo.Dialog.Message(mygo.MessageOptions{
				Type:          mygo.MessageWarning,
				Message:       tr("Quit Paddock?", "退出 Paddock？"),
				Detail:        quitText(agents, devices),
				Buttons:       []string{tr("Keep running in the background", "在后台继续运行"), tr("Quit", "退出"), tr("Cancel", "取消")},
				DefaultButton: 0,
				CancelButton:  2,
			})
			if err != nil {
				return
			}
			switch r.Button {
			case 0:
				mygo.RunOnMain(func() { d.win.Hide() })
			case 1:
				quitAsked.Store(true)
				mygo.App.Quit()
			}
		}()
	})
}

func nAgents(n int) string {
	switch {
	case uiLanguage() == "zh":
		return fmt.Sprintf("%d 个 Agent ", n)
	case n == 1:
		return "1 agent"
	}
	return fmt.Sprintf("%d agents", n)
}

func nDevices(n int) string {
	switch {
	case uiLanguage() == "zh":
		return fmt.Sprintf("%d 台设备", n)
	case n == 1:
		return "1 connected device"
	}
	return fmt.Sprintf("%d connected devices", n)
}
