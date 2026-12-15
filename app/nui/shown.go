package nui

// Whether the window a drawing is in shows. A phone's tabs are windows
// of their own, each with its own display link: a tab out of sight still
// draws whenever it is asked to, so a drawing that moves by itself (a
// working dot, a countdown) in a tab the person left would go on asking
// for frames nobody sees. The phone's shell tells each tab's view how to
// know (PhoneViewTab); such drawings take ViewShown in their build and
// ask for no more frames while it is false. The tab builds again as it is
// chosen, and they start again then.
//
// A desktop window needs none of this: MyGo holds its frames while it is
// hidden, minimised or (on macOS) covered.

// buildingShown is the check of the view that builds now (nil: always
// shown). Views build on the main thread one at a time, each setting it
// first.
var buildingShown func() bool

func alwaysShown() bool { return true }

// ViewShown is, in a build, the check that the window of the view shows,
// for its drawings to call as they paint.
func ViewShown() func() bool {
	if f := buildingShown; f != nil {
		return f
	}
	return alwaysShown
}
