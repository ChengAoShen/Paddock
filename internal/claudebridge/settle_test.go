package claudebridge

import (
	"time"

	"paddock/internal/claudetui"
)

// The fake Claude Code takes keys at once: the settle before them is
// the real one's.
func init() { claudetui.KeySettle = 10 * time.Millisecond }
