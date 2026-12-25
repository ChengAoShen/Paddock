//go:build !js

// Package pagetest tests the native pages together, in the app's frame. It
// is apart from package nui because nui's own tests register stand-in pages
// under the real ones' names.
package pagetest

import _ "paddock/app/nui/pages/all"
