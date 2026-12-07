package main

// The automation plugin lets tests and agents drive the app (windows,
// elements, input, page scripts, captures) over the socket MYGO_AUTOMATION
// names; release builds of `mygo build` leave it out.
import _ "github.com/egoist/mygo/plugins/automation"
