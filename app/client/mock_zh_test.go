package client

import (
	"context"
	"testing"
)

func TestMockChinese(t *testing.T) {
	MockLanguage = "zh"
	defer func() { MockLanguage = "en" }()
	m := NewMock(false)
	ws, err := m.Workspace(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, task := range ws.Tasks {
		if task.Title == "Web 端通行密钥登录" {
			found = true
		}
		if task.ID == "" || task.Title == "Passkey sign-in for the web app" {
			t.Fatalf("task not translated or lost its ID: %+v", task)
		}
	}
	if !found {
		t.Fatal("the passkey task did not come out in Chinese")
	}
	for _, a := range ws.Agents {
		if a.ID == "a-lead" && a.Name != "主控" {
			t.Fatalf("lead is named %q", a.Name)
		}
		if a.ID == "a-lead" && a.ProgramName != "Claude Code" {
			t.Fatalf("product names must stay: %q", a.ProgramName)
		}
	}
}
