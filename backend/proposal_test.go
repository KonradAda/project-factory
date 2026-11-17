package main

import (
	"strings"
	"testing"
)

func TestMigratePromptDiscussFirst(t *testing.T) {
	old := "## Faza realizacji\n- Odpowiadasz na pytania użytkownika o postęp, przyjmujesz zmiany wymagań i przekładasz je na zadania (akcje add_task/update_task/cancel_task).\n- reszta\n"
	got := migratePrompt(old)
	if !strings.Contains(got, orchDiscussFirst) || strings.Contains(got, "przekładasz je na zadania") {
		t.Fatalf("migracja nie podmieniła reguły:\n%s", got)
	}
	if migratePrompt(got) != got {
		t.Fatal("migracja nie jest idempotentna")
	}
}

func TestNeedsApproval(t *testing.T) {
	for typ, want := range map[string]bool{"add_task": true, "update_task": true, "cancel_task": true,
		"answer_task": false, "pause": false, "resume": false, "run_background": false, "ready_for_spec": false} {
		if needsApproval(Action{Type: typ}) != want {
			t.Errorf("%s: want %v", typ, want)
		}
	}
}
