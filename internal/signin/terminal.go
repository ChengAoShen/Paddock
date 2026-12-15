package signin

import (
	"time"

	"paddock/internal/providers"
)

// A program of providers.ProgramHomes signs in with its own login command
// (`kimi login`, `copilot login`, `droid` and /login…), which the app runs
// in a terminal with the program's variable set to the new home (agentd's
// sign-in terminal). Paddock watches the home and finishes once the
// program has written its sign-in there.

// SignInPoll is how often a terminal sign-in's home is looked at.
var SignInPoll = time.Second

func (f *flow) beginTerminal() error {
	h := providers.ProgramHomeKind(f.st.Kind)
	// its conversations are kept with the person's own (shared history)
	_ = h.ShareHistory(f.home, h.Own())
	f.st.Terminal, f.st.Program, f.st.Login, f.st.Slash = true, h.Program, h.Login, h.Slash
	f.st.Var, f.st.Home = h.Variable(), f.home
	stop := make(chan struct{})
	f.stop = func() { close(stop) }
	go func() {
		t := time.NewTicker(SignInPoll)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-f.done:
				return
			case <-t.C:
				if who, ok := h.Signed(f.home); ok {
					if who == "" {
						who = h.Name
					}
					f.signedIn(who)
					return
				}
			}
		}
	}()
	return nil
}
