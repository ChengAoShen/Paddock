// Command docgen makes the website's documentation (site/docs/ and
// site/zh/docs/) from the Markdown in site/docs-src/: one page per file,
// in the site's own header and footer, with the sidebar, the page's
// headings, previous and next, and a small search index. Run it from the
// repository's root after editing a page; its output is committed:
//
//	go run ./site/tools/docgen
//
// docgen_test.go checks that the committed pages are what it makes, so a
// page edited without running it, or an agent program's record changed in
// internal/agentcfg (the Agent programs page's table), fails the tests.
//
// The Markdown is a small subset: # headings (## and ### may end in
// {#id}, the same id in both languages), paragraphs, - and 1. lists,
// > notes, | tables |, ``` code, `code`, **bold**, *em*, [links](slug#id),
// ![pictures](/img/...), <kbd> keys, {{agents-table}}.
package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	out, err := build(".")
	if err != nil {
		fmt.Fprintln(os.Stderr, "docgen:", err)
		os.Exit(1)
	}
	for _, dir := range outDirs {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintln(os.Stderr, "docgen:", err)
			os.Exit(1)
		}
	}
	for path, b := range out {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "docgen:", err)
			os.Exit(1)
		}
		if err := os.WriteFile(path, b, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "docgen:", err)
			os.Exit(1)
		}
	}
	fmt.Printf("docgen: %d files in %v\n", len(out), outDirs)
}
