// Package all registers every native page: the app and the browser build
// import it for its side effects. A new page's package adds its import
// here (one line each, sorted).
package all

import (
	_ "paddock/app/nui/pages/agents"
	_ "paddock/app/nui/pages/devices"
	_ "paddock/app/nui/pages/newtask"
	_ "paddock/app/nui/pages/quotas"
	_ "paddock/app/nui/pages/routing"
	_ "paddock/app/nui/pages/settings"
)
