package approvals

import (
	"testing"

	"paddock/app/client"
)

// A free answer that is optional (a question of words only, beside one
// that was answered) left empty does not hold the answers back.
func TestQuestionsReady(t *testing.T) {
	pick := client.Question{ID: "a", Options: []client.QuestionOption{{Label: "Yes"}, {Label: "No"}}, Free: true}
	words := client.Question{ID: "b", Free: true}
	for _, tc := range []struct {
		name string
		qs   []client.Question
		ans  map[string][]string
		text map[string]string
		want bool
	}{
		{"nothing answered", []client.Question{pick, words}, nil, nil, false},
		{"choice, words empty", []client.Question{pick, words}, map[string][]string{"a": {"Yes"}}, map[string]string{"b": "  "}, true},
		{"own words for the choice", []client.Question{pick, words}, nil, map[string]string{"a": "maybe"}, true},
		{"words only, choice missing", []client.Question{pick, words}, nil, map[string]string{"b": "note"}, false},
		{"one question of words, empty", []client.Question{words}, nil, nil, false},
		{"one question of words", []client.Question{words}, nil, map[string]string{"b": "note"}, true},
	} {
		if got := questionsReady(tc.qs, tc.ans, tc.text); got != tc.want {
			t.Errorf("%s: ready %v, want %v", tc.name, got, tc.want)
		}
	}
}
