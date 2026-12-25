package quotas

import (
	"context"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"paddock/app/client"
	"paddock/app/client/sample"
	"paddock/app/nui/nuitest"
)

type recordingExternalImporter struct {
	*sample.Mock
	scanCount int
	applied   []string
}

func (r *recordingExternalImporter) ScanExternalConfigs(ctx context.Context) (*client.ExternalScanResult, error) {
	r.scanCount++
	return r.Mock.ScanExternalConfigs(ctx)
}

func (r *recordingExternalImporter) ApplyExternalConfigs(ctx context.Context, ids []string) (*client.ExternalApplyResult, error) {
	r.applied = slices.Clone(ids)
	return r.Mock.ApplyExternalConfigs(ctx, ids)
}

func TestExternalImportDialog(t *testing.T) {
	src := &recordingExternalImporter{Mock: sample.New(false)}
	_, tt := joinedApp(t, src, "/quotas")
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatal(err)
		}
		nuitest.Settle(tt)
	}
	click("Import from tools…")
	for _, label := range []string{"Read-only scan: original tool files are never modified.", "OpenRouter", "https://openrouter.ai/api/v1", "CC Switch · …4821", "Claude Code · …1973", "Already in Paddock", "Import selected"} {
		if !tt.HasText(label) {
			t.Errorf("dialog missing %q", label)
		}
	}
	tt.Key(0, ui.KeyEscape)
	nuitest.Settle(tt)
	if tt.HasText("Import selected") || src.scanCount != 1 || len(src.applied) != 0 {
		t.Fatal("Escape did not dismiss scan preview")
	}
	click("Import from tools…")
	click("Select OpenRouter")
	click("Select Anthropic")
	click("Import selected")
	if !slices.Equal(src.applied, []string{"external-anthropic"}) || !tt.HasText("Imported 0 providers") {
		t.Fatalf("checkbox selection was not honored: %v", src.applied)
	}
	click("Import from tools…")
	click("Import selected")
	if src.scanCount != 3 || !slices.Equal(src.applied, []string{"external-openrouter"}) || tt.HasText("Import selected") {
		t.Fatalf("did not apply only the new provider: scans=%d, applied=%v", src.scanCount, src.applied)
	}
	if !tt.HasText("Imported 1 providers") {
		t.Fatal("import toast missing")
	}
}

func TestExternalImportRequiresFullPermission(t *testing.T) {
	_, tt := joinedApp(t, &joinedSample{Mock: sample.New(false), perm: "approve"}, "/quotas")
	if tt.HasText("Import from tools…") {
		t.Error("import shown without full permission")
	}
}
