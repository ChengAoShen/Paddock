// Package parts lists the parts of the team layer outside its core
// (team.Part), for the one place that assembles a Hub
// (internal/localhost) and for tests that want the whole team layer.
package parts

import (
	"paddock/internal/checkout"
	"paddock/internal/team"
	"paddock/internal/team/advisor"
	"paddock/internal/team/secretary"
	"paddock/internal/team/split"
)

// All is a new instance of every part, in the order they attach.
func All() []team.Part {
	return []team.Part{checkout.New(), secretary.New(), advisor.New(), split.New()}
}
