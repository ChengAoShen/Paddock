//go:build !js

package pagetest

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui"
)

// phoneSample opens path, in lang, in the phone's view of the sample (the Secretary
// on), 402 × 874.
func phoneSample(t *testing.T, path, lang string, setup ...func(*sample.Mock)) *ui.Tester {
	t.Helper()
	nui.SetLang(lang)
	client.SetLanguage(lang, lang != "zh")
	t.Cleanup(func() { nui.SetLang("en"); client.SetLanguage("en", true) })
	m := sample.New(false)
	m.SetSecretary(true)
	for _, fn := range setup {
		fn(m)
	}
	b := nui.NewSourceBackend(m, nui.Platform{OS: "ios", Phone: true, Sample: true, NoSampleChip: true, ShellVersion: "test"})
	t.Cleanup(func() { b.Close() })
	a := nui.New(b, nui.Options{Start: path, Sync: true})
	t.Cleanup(a.Close)
	tt := ui.NewTesterWith(a.PhoneView(path), 402, 874, ui.TesterOptions{})
	for range 6 {
		tt.Frame()
	}
	return tt
}
