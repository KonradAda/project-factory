package main

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestResolveScriptAndCandidates(t *testing.T) {
	ws := t.TempDir()
	_ = os.MkdirAll(filepath.Join(ws, "scripts"), 0o755)
	for _, f := range []string{"run.cmd", "scripts/dev.ps1", "scripts/notes.txt", "README.md"} {
		_ = os.WriteFile(filepath.Join(ws, f), []byte("x"), 0o644)
	}
	if got, err := resolveScript(ws, ` "run.cmd" `); err != nil || got != filepath.Join(ws, "run.cmd") {
		t.Fatalf("względna: %q %v", got, err)
	}
	abs := filepath.Join(ws, "scripts", "dev.ps1")
	if got, err := resolveScript(ws, abs); err != nil || got != abs {
		t.Fatalf("bezwzględna: %q %v", got, err)
	}
	for _, bad := range []string{"", "README.md", "brak.cmd", "scripts"} {
		if _, err := resolveScript(ws, bad); err == nil {
			t.Errorf("%q powinno być odrzucone", bad)
		}
	}
	want := []string{"run.cmd", filepath.Join("scripts", "dev.ps1")}
	if got := launchCandidates(ws); !reflect.DeepEqual(got, want) {
		t.Fatalf("kandydaci: %v", got)
	}
	if !validAppURL("http://localhost:5173") || validAppURL("localhost:5173") || validAppURL("javascript:alert(1)") {
		t.Fatal("walidacja adresu")
	}
}
