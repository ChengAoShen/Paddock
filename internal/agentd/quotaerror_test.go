package agentd

import "testing"

// A refusal that names the Quotas page is not one for want of allowance.
func TestQuotaErrorNotForPaddocksNames(t *testing.T) {
	for s, want := range map[string]bool{
		`API Error: 400 no provider serves model "x". No account in the pool serves it: add one on the Quotas page.`: false,
		"The sign-in of a@b.c in the pool ended. Sign in again on the Quotas page.":                                  false,
		"You exceeded your current quota": true,
		"API Error: 429 slow down":        true,
	} {
		if got := quotaError(s); got != want {
			t.Errorf("%q: %v, want %v", s, got, want)
		}
	}
}
