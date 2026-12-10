package pool

import (
	"testing"
	"time"
)

// A GLM Coding Plan's spent window names its reset in Beijing time, and
// its empty balance is credit, not a rate: each rests the key as it says.
func TestZhipuRefusals(t *testing.T) {
	at := time.Now().Add(3 * time.Hour).In(time.FixedZone("CST", 8*3600)).Truncate(time.Second)
	for _, body := range []string{
		`{"type":"error","error":{"type":"rate_limit_error","message":"[1308][已达到 5 小时的使用上限。您的限额将在 ` + at.Format("2006-01-02 15:04:05") + ` 重置。]"}}`,
		`{"error":{"code":"1310","message":"Weekly/Monthly Limit Exhausted. Your limit will reset at ` + at.Format("2006-01-02 15:04:05") + `"}}`,
	} {
		kind, reset := Classify(429, nil, []byte(body))
		if kind != FailQuota || !reset.Equal(at) {
			t.Errorf("%s: %v until %v, want quota until %v", body, kind, reset, at)
		}
	}
	if kind, _ := Classify(429, nil, []byte(`{"error":{"code":"1113","message":"余额不足或无可用资源包,请充值。"}}`)); kind != FailCredit {
		t.Errorf("1113: %v", kind)
	}
}
