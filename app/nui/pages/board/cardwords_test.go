package board

import (
	"testing"

	"paddock/app/client"
)

// A column card says its role once, in the page's words: a real board
// showed "Lead  lead".
func TestCardWords(t *testing.T) {
	if n, r := cardWords(client.Agent{Name: "lead", Role: client.RoleLead}); n != "Lead" || r != "" {
		t.Errorf("lead: %q %q", n, r)
	}
	if n, r := cardWords(client.Agent{Name: "calc", Role: client.Role("worker")}); n != "calc" || r != "worker" {
		t.Errorf("worker: %q %q", n, r)
	}
}
