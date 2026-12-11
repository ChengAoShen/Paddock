package graph

// ⌘Z on the Graph undoes the last change of its structure: a draft made,
// moved under another card or deleted, a role changed, a running agent
// put under another or taken out of its team, a card dragged. Each change
// pushes its inverse; ⌘Z runs the last one. The stack is the view's (it
// goes with the window), at most undoMax deep.

import (
	"context"
	"time"

	"paddock/app/client"
	"paddock/app/nui"
)

const undoMax = 50

// editHold is how long the Graph keeps its order after an edit: a card
// just made, moved or changed stays where the person saw it.
const editHold = 4 * time.Second

// undoOp is one change's inverse.
type undoOp struct {
	label string
	undo  func(g *gview)
}

// pushUndo records the inverse of a change just made.
func (g *gview) pushUndo(label string, undo func(g *gview)) {
	s := g.s
	s.undo = append(s.undo, undoOp{label: label, undo: undo})
	if len(s.undo) > undoMax {
		s.undo = s.undo[len(s.undo)-undoMax:]
	}
	s.editAt = g.now
}

// undoLast runs the last change's inverse.
func (g *gview) undoLast() {
	s := g.s
	if len(s.undo) == 0 {
		return
	}
	op := s.undo[len(s.undo)-1]
	s.undo = s.undo[:len(s.undo)-1]
	op.undo(g)
	s.editAt = g.now
	g.p.App.Toast(nui.T("Undone: {0}", op.label))
}

// putDraftAs saves a draft as it was (Undo of a change to it).
func (g *gview) putDraftAs(d client.Draft) {
	if g.s.ed.id() == d.ID {
		g.s.ed = draftEd{}
	}
	g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
		_, err := ops.PutDraft(ctx, d)
		return err
	}, nil)
}

// undoDraftChange records a draft as it is, before a change.
func (g *gview) undoDraftChange(label, id string) {
	d := client.DraftOf(g.w, client.Agent{ID: id, Draft: true})
	if d == nil {
		return
	}
	was := *d
	if g.s.ed.id() == id {
		was = g.s.ed.Local
	}
	g.pushUndo(label, func(g *gview) { g.putDraftAs(was) })
}

// undoDelete records a draft before it is deleted: Undo makes it again
// and puts back under it the drafts that moved to its parent.
func (g *gview) undoDelete(id string) {
	d := client.DraftOf(g.w, client.Agent{ID: id, Draft: true})
	if d == nil {
		return
	}
	was := *d
	if g.s.ed.id() == id {
		was = g.s.ed.Local
	}
	var kids []client.Draft
	for _, x := range g.w.Drafts {
		if x.Parent == id {
			kids = append(kids, x)
		}
	}
	g.pushUndo(nui.T("Delete draft"), func(g *gview) {
		s := g.s
		re := was
		re.ID, re.Team, re.Repo = "", "", ""
		var made client.Draft
		g.draftDo(func(ctx context.Context, ops client.TeamAPI) error {
			var err error
			if made, err = ops.PutDraft(ctx, re); err != nil {
				return err
			}
			for _, k := range kids {
				k.Parent = made.ID
				if _, err := ops.PutDraft(ctx, k); err != nil {
					return err
				}
			}
			return nil
		}, func() { s.selected, s.ed, s.newDraft = made.ID, draftEd{}, made.ID })
	})
}

// undoAttach records where a running agent is before it goes under
// another (or out of its team).
func (g *gview) undoAttach(id string) {
	a := agentByID(g.w, id)
	if a == nil {
		return
	}
	was := a.ParentID
	g.pushUndo(nui.T("Move"), func(g *gview) {
		if was == "" {
			g.detachNow(id)
			return
		}
		g.attachNow(id, was)
	})
}

// undoOffset records a card's dragged offset before a drag.
func (g *gview) undoOffset(id string, was Offset, had bool) {
	by := CurrentPrefs(g.p.App).GroupBy
	g.pushUndo(nui.T("Move"), func(g *gview) {
		SetPrefs(g.p.App, func(p *Prefs) {
			pos := p.Pos[by]
			if pos == nil {
				return
			}
			if had {
				pos[id] = was
			} else {
				delete(pos, id)
			}
		})
	})
}
