package main

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Przenośność Fabryki między komputerami:
//   - lokalne ustawienia maszyny w pliku factory.local.env (KEY=VALUE, nie przenoszony),
//   - kopia historii sesji orkiestratora w data/projects/<id>/sessions/ (Claude CLI trzyma je w ~/.claude),
//   - naprawa ścieżek worktree zadań po zmianie położenia katalogu.

// loadLocalEnv wczytuje plik KEY=VALUE (# komentarze); zmienne już ustawione w środowisku mają pierwszeństwo.
func loadLocalEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k, v = strings.TrimSpace(k), strings.Trim(strings.TrimSpace(v), `"'`)
		if _, set := os.LookupEnv(k); !set && k != "" {
			_ = os.Setenv(k, v)
		}
	}
}

// claudeProjectsDir – katalog, w którym Claude Code CLI trzyma sesje (pusty, gdy nieznany).
func claudeProjectsDir() string {
	base := os.Getenv("CLAUDE_CONFIG_DIR")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		base = filepath.Join(home, ".claude")
	}
	return filepath.Join(base, "projects")
}

var nonAlnum = regexp.MustCompile(`[^A-Za-z0-9]`)

// claudeSessionPath – miejsce, w którym CLI szuka sesji dla katalogu roboczego dir.
func claudeSessionPath(dir, id string) string {
	pd := claudeProjectsDir()
	if pd == "" {
		return ""
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = dir
	}
	return filepath.Join(pd, nonAlnum.ReplaceAllString(abs, "-"), id+".jsonl")
}

// findClaudeSession – lokalny plik sesji (dokładna ścieżka albo dowolny katalog projektów CLI); "" gdy brak.
func findClaudeSession(dir, id string) string {
	if p := claudeSessionPath(dir, id); p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if pd := claudeProjectsDir(); pd != "" {
		if m, _ := filepath.Glob(filepath.Join(pd, "*", id+".jsonl")); len(m) > 0 {
			return m[0]
		}
	}
	return ""
}

// claudeSessionExists – czy CLI ma lokalnie zapis sesji. Gdy nie da się tego ustalić, zakłada, że tak.
func claudeSessionExists(dir, id string) bool {
	pd := claudeProjectsDir()
	if pd == "" {
		return true
	}
	if _, err := os.Stat(pd); err != nil {
		return true
	}
	return findClaudeSession(dir, id) != ""
}

func (a *App) sessionBackupPath(pid, id string) string {
	return filepath.Join(a.dataDir, "projects", pid, "sessions", id+".jsonl")
}

// backupSession – kopiuje plik sesji orkiestratora do data/, żeby przeniósł się razem z Fabryką.
func (a *App) backupSession(pid, dir, id string) {
	if id == "" {
		return
	}
	src := findClaudeSession(dir, id)
	if src == "" {
		return
	}
	dst := a.sessionBackupPath(pid, id)
	if si, err := os.Stat(src); err == nil {
		if di, err := os.Stat(dst); err == nil && di.Size() == si.Size() && !di.ModTime().Before(si.ModTime()) {
			return // aktualna kopia
		}
	}
	if err := copyFile(src, dst); err == nil {
		// zostawiamy tylko kopię bieżącej sesji
		if m, _ := filepath.Glob(filepath.Join(filepath.Dir(dst), "*.jsonl")); len(m) > 1 {
			for _, p := range m {
				if p != dst {
					_ = os.Remove(p)
				}
			}
		}
	}
}

// restoreSession – gdy CLI nie ma sesji lokalnie, a w data/ jest kopia, odtwarza ją tam, gdzie CLI jej szuka.
func (a *App) restoreSession(pid, dir, id string) bool {
	if id == "" || findClaudeSession(dir, id) != "" {
		return false
	}
	src := a.sessionBackupPath(pid, id)
	dst := claudeSessionPath(dir, id)
	if dst == "" {
		return false
	}
	if _, err := os.Stat(src); err != nil {
		return false
	}
	return copyFile(src, dst) == nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// repairWorktrees – po przeniesieniu Fabryki w inne miejsce poprawia zapisane ścieżki worktree zadań
// i linki git (git worktree repair), żeby rozpoczęte zadania równoległe dało się kontynuować.
func (a *App) repairWorktrees(s *ProjectStore) {
	st := s.Snapshot()
	ws := a.workspace(st)
	if _, err := os.Stat(filepath.Join(ws, ".git")); err != nil {
		return
	}
	var dirs []string
	s.Update(func(st *State) {
		for _, t := range st.Tasks {
			if t.Worktree == "" {
				continue
			}
			want := a.worktreeDir(*st, t.ID)
			if filepath.Clean(t.Worktree) != want {
				t.Worktree = want
			}
			if _, err := os.Stat(want); err == nil {
				dirs = append(dirs, want)
			}
		}
	})
	if len(dirs) > 0 {
		_, _ = gitRun(ws, append([]string{"worktree", "repair"}, dirs...)...)
	}
	_, _ = gitRun(ws, "worktree", "prune")
}
