package board

import (
	"paddock/app/client"
)

// The secretary on the board: no tab of the right panel (that is
// Approvals · Team messages only, SPEC-界面 §3; on a computer the secretary
// lives in the sidebar's pinned row and the overview's widget). Its
// messages on the team bus carry its mark (isSecretary). On a phone it is
// pinned at the top of Conversations (nui.PhoneSecretaryRow).

// isSecretary says whether id is the secretary's session (a message from
// it on the team bus).
func isSecretary(w *client.Workspace, id string) bool {
	return w != nil && w.Secretary != nil && id != "" && w.Secretary.Session == id
}
