//go:build !unix

package agentd

func termSize() (int, int)           { return 0, 0 }
func watchSize(func(cols, rows int)) {}
