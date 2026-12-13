package graph

import (
	"github.com/egoist/mygo/ui"
	"paddock/app/nui"
)

type graphState struct {
	widths     map[string]float32
	prefsNow   Prefs
	prefsVer   int
	searchQ    string
	searchI    int
	searchVer  int
	grab       func(*state)
	last       *state
	menuAt     *state // the state that hosted the "＋ New" menu this frame: the Graph's, or NewMenuHost's
	selectNext string // a draft NewMenuHost made, for the Graph to select and open once it shows
	newAsk     struct {
		on bool
		r  ui.Rect
	}
}

func pageStateOf(a *nui.App) *graphState {
	return nui.StateOf[graphState](a, "pages.board.graph", func() *graphState {
		return &graphState{
			widths: map[string]float32{},
			prefsNow: Prefs{GroupBy: ByProject, Sort: SortAttention, Dir: "lr", Spacing: "compact", Base: "auto",
				Fold: map[string]bool{}, Pos: map[GroupBy]map[string]Offset{}},
		}
	})
}
