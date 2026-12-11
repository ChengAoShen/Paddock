package quotas

import (
	"context"
	"github.com/egoist/mygo/ui"
	"paddock/app/client"
	"paddock/app/nui"
	"time"
)

type quotaState struct {
	poolAsk struct {
		open bool
		s    client.MachineSignIn
		busy bool
		err  string
	}
	relayCallback func(*client.SignIn, func(context.Context, string) (*client.SignIn, error), func(*client.SignIn, error), client.RelayPages) (*client.CallbackRelay, error)
	signInPoll    time.Duration
	addForm       addState
	added         addedState
}

type addState struct {
	app          *nui.App
	presets      []client.Preset
	loaded, busy bool
	vendor, way  string // way: "signin" or "key"
	plan, key    string
	err          string
	sign         *client.SignIn // the sign-in running, or the one that failed
	paste        string
	openPage     bool       // open sign.URL in the next frame
	asking       bool       // Escape asked whether to stop the waiting sign-in
	router       *ui.Router // the window the sheet shows in
	try          int        // counts sign-ins started: an answer to an older one is let go
	// relay listens, on a joined machine, where the sign-in's page sends
	// the browser back, and hands that to the Hub; noRelay: it could not
	// (the port is taken here), so the paste box is the way.
	relay   *client.CallbackRelay
	noRelay bool
}
type addedState struct {
	app                  *nui.App
	kind, provider, user string
	before               map[string]bool // the accounts there before
	until                time.Time
}

func (s *quotaState) ResetPageState() {
	s.addForm.relay.Close()
}

func pageStateOf(a *nui.App) *quotaState {
	return nui.StateOf[quotaState](a, "pages.quotas", func() *quotaState { return &quotaState{relayCallback: client.RelayCallback, signInPoll: time.Second} })
}
