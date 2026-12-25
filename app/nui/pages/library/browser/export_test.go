package browser

import (
	"paddock/app/client"
	"paddock/app/nui"
)

// SetLocalBrowser gives a the browser of this computer the tests make.
func SetLocalBrowser(a *nui.App, newBrowser func() *client.LocalBrowser) {
	factoryOf(a).newBrowser = newBrowser
}
