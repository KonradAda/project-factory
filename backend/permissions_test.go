package main

import (
	"os"
	"slices"
	"strings"
	"testing"
)

func TestPermissionArgs(t *testing.T) {
	if got := permissionArgs(""); !slices.Equal(got, []string{"--dangerously-skip-permissions"}) {
		t.Fatalf("domyślnie tryb pełny, jest %v", got)
	}
	if got := permissionArgs("zly"); !slices.Equal(got, []string{"--dangerously-skip-permissions"}) {
		t.Fatalf("nieznany tryb = pełny, jest %v", got)
	}
	if got := permissionArgs("auto"); !slices.Equal(got, []string{"--permission-mode", "auto"}) {
		t.Fatalf("tryb auto, jest %v", got)
	}
}

func TestSystemPromptHasPermissionRuleOnlyInAuto(t *testing.T) {
	a := NewApp(t.TempDir())
	if err := os.MkdirAll(a.promptsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(a.promptPath("developer"), []byte("ROLA\n"), 0o644)
	read := func() string {
		b, err := os.ReadFile(a.systemPromptFile("developer"))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if strings.Contains(read(), "## Uprawnienia (tryb auto)") {
		t.Fatal("tryb pełny nie powinien mieć reguły uprawnień")
	}
	a.cfgMu.Lock()
	a.cfg.PermissionMode = permissionAuto
	a.cfgMu.Unlock()
	if !strings.Contains(read(), "## Uprawnienia (tryb auto)") {
		t.Fatal("tryb auto powinien dodać regułę uprawnień")
	}
}
