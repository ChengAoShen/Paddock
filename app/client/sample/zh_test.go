package sample

import (
	"context"
	"testing"

	"paddock/app/client"
)

func TestMockChinese(t *testing.T) {
	client.SetLanguage("zh", client.EnglishRolesOn())
	defer func() { client.SetLanguage("en", client.EnglishRolesOn()) }()
	m := New(false)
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
	// The lead's message to you shows in the inbox: an English sentence
	// was left in the Chinese sample.
	for _, msg := range ws.Messages {
		if msg.ID == "m9" && msg.Text != "后端和前端都在等你批准。管理员必须用通行密钥，还是可选？" {
			t.Errorf("m9 in Chinese: %q", msg.Text)
		}
	}
	for _, a := range ws.Agents {
		if a.ID == "a-lead" && a.Name != "负责人" {
			t.Fatalf("lead is named %q", a.Name)
		}
		if a.ID == "a-lead" && a.ProgramName != "Claude Code" {
			t.Fatalf("product names must stay: %q", a.ProgramName)
		}
	}
}
