package nui

// OpenBeside opens session id's conversation beside the one shown, as a
// column of its own (⌘-click on a Graph card). The side-by-side columns
// set it; nil until they do, and the Graph then opens the conversation in
// place.
var OpenBeside func(a *App, id string)
