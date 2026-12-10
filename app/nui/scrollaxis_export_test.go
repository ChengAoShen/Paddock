package nui

import "time"

// ResetScrollAxisForTest clears process-wide gesture state between tests so
// virtual-clock advances in one test cannot bleed into the next.
func ResetScrollAxisForTest() {
	gesture.at = time.Time{}
	gesture.momentum = false
	gesture.ax = 0
	gesture.ay = 0
	gesture.sideways = false
	clearDown()
}
