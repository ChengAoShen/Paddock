package nui

import "sort"

// IconNames returns the names of the icon table, for the tests.
func IconNames() []string {
	var out []string
	for n := range iconNames {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
