package gateway

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
	"unicode"

	"paddock/internal/config"
	"paddock/internal/providers"
	"paddock/internal/signinimport"
)

// Adding a sign-in made on another machine of the network to the pool
// (internal/signinimport): the files that hold it arrive over the encrypted
// link (a joined desktop's device link, or the nodes link through the
// Hub's agentd), and are kept as a sign-in home of the Hub's own, as a
// sign-in made here would be, with the machine they came from noted in
// it. A device needs full permission (remote.GatewayPolicy).
//
//	POST /paddock/accounts/import {"machine", "kind", "key", "account"?, "files": {name: base64}}
//	  -> {"account", "added", "restart"}; 409 when the pool has the account already

// ImportRequest is POST /paddock/accounts/import's body.
type ImportRequest struct {
	Machine string `json:"machine"`
	signinimport.Bundle
}

// maxImport bounds the request: a sign-in is a few KB.
const maxImport = 4 * signinimport.MaxFile

func (g *Gateway) importAccount(w http.ResponseWriter, r *http.Request) {
	var req ImportRequest
	body, err := io.ReadAll(io.LimitReader(r.Body, maxImport+1))
	if err == nil && len(body) > maxImport {
		err = errors.New("the request is too large")
	}
	if err == nil {
		err = json.Unmarshal(body, &req)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	machine := strings.TrimSpace(req.Machine)
	if !goodMachineName(machine) {
		http.Error(w, "say which machine the sign-in is from", http.StatusBadRequest)
		return
	}
	account, err := signinimport.Check(&req.Bundle)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if want := strings.TrimSpace(req.Account); want != "" && !strings.EqualFold(want, account) {
		http.Error(w, "the sign-in is not the account that was offered", http.StatusBadRequest)
		return
	}
	if g.pooled(req.Kind, req.Key) {
		http.Error(w, account+" is in the pool already", http.StatusConflict)
		return
	}
	home, err := signinimport.WriteHome(config.Home(), &req.Bundle, signinimport.Source{
		Machine: machine, Account: account, By: requester(r), Imported: time.Now().UTC()})
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	added, restart := g.addHome(req.Kind, home)
	if !added && !restart {
		// the provider has it already (by token, or a race)
		os.RemoveAll(home)
		http.Error(w, account+" is in the pool already", http.StatusConflict)
		return
	}
	g.log.Info("account imported", "kind", req.Kind, "account", account, "machine", machine, "by", requester(r))
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"account": account, "added": added, "restart": restart})
}

// goodMachineName: a machine's name as shown, short and on one line.
func goodMachineName(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}

// pooled says whether the pool has the account of kind whose
// signinimport.Key is key.
func (g *Gateway) pooled(kind, key string) bool {
	for _, p := range g.provs() {
		id, ok := p.(providers.Identifier)
		if !ok || p.Kind() != kind {
			continue
		}
		for _, a := range p.Accounts() {
			if signinimport.Key(kind, id.Identity(a.ID)) == key {
				return true
			}
		}
	}
	return false
}

// homeSources caches the machine each sign-in home came from ("" for one
// signed in on the Hub): a home's note does not change.
var homeSources sync.Map // home -> string

// sourceOf is the machine home's sign-in was copied from, "" for one
// signed in on the Hub.
func sourceOf(home string) string {
	if home == "" {
		return ""
	}
	if v, ok := homeSources.Load(home); ok {
		return v.(string)
	}
	src, _ := signinimport.ReadSource(home)
	homeSources.Store(home, src.Machine)
	return src.Machine
}
