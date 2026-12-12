// Package navgesture keeps iOS's back gesture to the screen's left edge. iOS
// 26 lets a swipe anywhere on a page go back, which took selecting text or a
// sideways scroll for it. Importing the package brings its native code;
// Apply also fixes stacks made before it loaded. Elsewhere it does nothing.
package navgesture

import (
	"context"

	"github.com/egoist/mygo"
)

// Apply turns the anywhere-on-the-page back gesture off on every stack shown.
func Apply() {
	mygo.App.WhenReady(func() {
		go mygo.Native("navgesture").Call(context.Background(), "apply", nil, nil)
	})
}
