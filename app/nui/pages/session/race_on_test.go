//go:build race

package session

// raceDetector: built with -race, where every memory access is watched
// and a frame's time says nothing about the app's.
const raceDetector = true
