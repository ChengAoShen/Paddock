package client

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"paddock/internal/team"
	"paddock/internal/workflow"
)

// fillAll gives every exported field of v a value that is not zero, so a
// field the app's copy lacks is lost in the round trip below.
func fillAll(t *testing.T, v reflect.Value, path string) {
	t.Helper()
	switch v.Kind() {
	case reflect.Struct:
		if v.Type() == reflect.TypeOf(time.Time{}) {
			v.Set(reflect.ValueOf(time.Date(2026, 12, 20, 18, 0, 0, 0, time.UTC)))
			return
		}
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fillAll(t, v.Field(i), path+"."+v.Type().Field(i).Name)
			}
		}
	case reflect.String:
		v.SetString("x-" + path)
	case reflect.Int, reflect.Int64:
		if v.Type() == reflect.TypeOf(workflow.Duration(0)) {
			v.SetInt(int64(90 * time.Second))
			return
		}
		v.SetInt(7)
	case reflect.Float64:
		v.SetFloat(42)
	case reflect.Bool:
		v.SetBool(true)
	case reflect.Slice:
		s := reflect.MakeSlice(v.Type(), 1, 1)
		fillAll(t, s.Index(0), path+"[0]")
		v.Set(s)
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		m.SetMapIndex(reflect.ValueOf("k"), reflect.ValueOf("v"))
		v.Set(m)
	case reflect.Pointer:
		p := reflect.New(v.Type().Elem())
		fillAll(t, p.Elem(), path)
		v.Set(p)
	default:
		t.Fatalf("%s: no filler for %s", path, v.Kind())
	}
}

// A rule the Hub has, read by the app and saved back unchanged, keeps
// every field of its WHEN and WHAT: the editor's save never drops what it
// does not show (a quota rule's thresholds, a deadline, overlap…).
func TestAutoRuleWhenWhatRoundTrip(t *testing.T) {
	var when workflow.When
	fillAll(t, reflect.ValueOf(&when).Elem(), "when")
	var what workflow.What
	fillAll(t, reflect.ValueOf(&what).Elem(), "what")
	// a review's choices must be ones the app's ReviewInput knows
	what.Review = &team.ReviewRequest{What: team.ReviewCommit, Commit: "abc", Base: "main"}

	for name, pair := range map[string][2]any{
		"when": {&when, new(AutoWhen)},
		"what": {&what, new(AutoWhat)},
	} {
		in, err := json.Marshal(pair[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(in, pair[1]); err != nil {
			t.Fatalf("%s: the app cannot read the Hub's: %v", name, err)
		}
		back, err := json.Marshal(pair[1])
		if err != nil {
			t.Fatal(err)
		}
		var a, b map[string]any
		_ = json.Unmarshal(in, &a)
		_ = json.Unmarshal(back, &b)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("%s changed in the app:\nhub: %s\napp: %s", name, in, back)
		}
	}
}

// Rules saved before this release (each WHEN kind the editor used to
// make) read and write back byte for byte.
func TestOldAutoRulesLoadUnchanged(t *testing.T) {
	for _, js := range []string{
		`{"kind":"schedule","cron":"0 3 * * *","tz":"Asia/Shanghai","missed":"once"}`,
		`{"kind":"github","branch":"main","events":["ci_failed"],"interval":"5m0s"}`,
		`{"kind":"watch","repo":"you/paddock","source":"pr","pr":218,"interval":"1m0s"}`,
		`{"kind":"watch","source":"deploy","command":"curl -fsS x","until":"ok"}`,
		`{"kind":"files","patterns":["src/**"],"debounce":"2s"}`,
		`{"kind":"done","place":"a-backend"}`,
		`{"kind":"idle_expiring_quota","provider":"anthropic","min_remaining":35,"max_hours":4}`,
		`{"kind":"deadline","deadline_at":"2026-12-20T18:00:00Z","buffer_minutes":60,"event_id":"ev1","start_policy":"before_deadline"}`,
	} {
		var w AutoWhen
		if err := json.Unmarshal([]byte(js), &w); err != nil {
			t.Fatal(err)
		}
		out, _ := json.Marshal(w)
		var a, b map[string]any
		_ = json.Unmarshal([]byte(js), &a)
		_ = json.Unmarshal(out, &b)
		if !reflect.DeepEqual(a, b) {
			t.Errorf("changed:\n in %s\nout %s", js, out)
		}
	}
}
