package llm

import (
	"strings"
	"testing"
)

func TestReadImageResultErrors(t *testing.T) {
	_, _, err := ReadImageResult(strings.NewReader("data: {\"type\":\"response.failed\",\"response\":{\"error\":{\"message\":\"no quota\"}}}\n\n"))
	if err == nil || err.Error() != "no quota" {
		t.Errorf("err %v", err)
	}
	img, _, err := ReadImageResult(strings.NewReader(`{"output":[{"type":"image_generation_call","result":"QUJD"}]}`))
	if err != nil || img != "QUJD" {
		t.Errorf("plain json: %q %v", img, err)
	}
}
