// Package all registers every native page: the app and the browser build
// import it for its side effects. A new page's package adds its import
// here (one line each, sorted).
package all

import (
	_ "paddock/app/nui/newmenu" // the "＋ New" menu every page opens (not a page)

	_ "paddock/app/nui/pages/agents"
	_ "paddock/app/nui/pages/board"
	_ "paddock/app/nui/pages/conversations"
	_ "paddock/app/nui/pages/deliverables"
	_ "paddock/app/nui/pages/devices"
	_ "paddock/app/nui/pages/home"
	_ "paddock/app/nui/pages/library"
	_ "paddock/app/nui/pages/me"
	_ "paddock/app/nui/pages/onboarding"
	_ "paddock/app/nui/pages/plan"
	_ "paddock/app/nui/pages/quotas"
	_ "paddock/app/nui/pages/reports"
	_ "paddock/app/nui/pages/routing"
	_ "paddock/app/nui/pages/session"
	_ "paddock/app/nui/pages/settings"
)
