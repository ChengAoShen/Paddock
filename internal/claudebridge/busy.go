package claudebridge

import "strings"

// busyWords are in the error the bridge answers when as many Claude Code
// processes run as may (Bridge.room): the machine is busy, which is no
// account's fault. The gateway queues such a request rather than rest
// the account it was for.
const busyWords = "as many as may run at once"

// IsBusy reports whether an error answer (its body or message) is the
// bridge's "every process is taken".
func IsBusy(body []byte) bool { return strings.Contains(string(body), busyWords) }
