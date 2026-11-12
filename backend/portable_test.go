package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadLocalEnv(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "factory.local.env")
	_ = os.WriteFile(p, []byte("# komentarz\nFACTORY_TEST_A = \"x y\"\nFACTORY_TEST_B=2\nzle\n"), 0o644)
	t.Setenv("FACTORY_TEST_B", "keep")
	os.Unsetenv("FACTORY_TEST_A")
	defer os.Unsetenv("FACTORY_TEST_A")
	loadLocalEnv(p)
	if v := os.Getenv("FACTORY_TEST_A"); v != "x y" {
		t.Fatalf("A=%q", v)
	}
	if v := os.Getenv("FACTORY_TEST_B"); v != "keep" {
		t.Fatalf("B=%q (zmienna środowiska powinna mieć pierwszeństwo)", v)
	}
}

func TestSessionBackupRestore(t *testing.T) {
	cfg := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", cfg)
	root := t.TempDir()
	a := NewApp(root)
	ws := filepath.Join(root, "workspaces", "demo_app")
	_ = os.MkdirAll(ws, 0o755)

	live := claudeSessionPath(ws, "sid1")
	if filepath.Base(filepath.Dir(live)) == "" || filepath.Dir(filepath.Dir(live)) != filepath.Join(cfg, "projects") {
		t.Fatalf("zła ścieżka sesji: %s", live)
	}
	_ = os.MkdirAll(filepath.Dir(live), 0o755)
	_ = os.WriteFile(live, []byte("{\"a\":1}\n"), 0o644)

	a.backupSession("p1", ws, "sid1")
	if _, err := os.Stat(a.sessionBackupPath("p1", "sid1")); err != nil {
		t.Fatalf("brak kopii: %v", err)
	}

	// "nowy komputer": brak lokalnej sesji, jest kopia w data/
	_ = os.RemoveAll(filepath.Join(cfg, "projects"))
	_ = os.MkdirAll(filepath.Join(cfg, "projects"), 0o755)
	if claudeSessionExists(ws, "sid1") {
		t.Fatal("sesja nie powinna istnieć przed odtworzeniem")
	}
	if !a.restoreSession("p1", ws, "sid1") {
		t.Fatal("nie odtworzono sesji")
	}
	if !claudeSessionExists(ws, "sid1") {
		t.Fatal("sesja powinna istnieć po odtworzeniu")
	}
}
