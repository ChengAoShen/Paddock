package claudebridge

import "strings"

// busyWords are in the error the bridge answers when every place for a
// Claude Code process is taken and its line hasn't moved for RoomWait
// (Bridge.room): the machine is busy, which is no account's fault. The
// gateway tells the agent to try again rather than rest the account it
// was for.
const busyWords = "as many as may run at once"

// IsBusy reports whether an error answer (its body or message) is the
// bridge's "every process is taken".
func IsBusy(body []byte) bool { return strings.Contains(string(body), busyWords) }
