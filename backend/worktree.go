package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// Równoległa realizacja zadań: każde zadanie w trybie "worktree" pracuje w osobnym git worktree
// (gałąź factory/task-N), a po przejściu wszystkich etapów jest scalane do głównej gałęzi projektu.
// Zadania w trybie "inplace" (realizacja po kolei, 1 agent) pracują bezpośrednio w katalogu projektu.

const (
	modeInPlace  = "inplace"
	modeWorktree = "worktree"
)

var gitLocks sync.Map // projectID -> *sync.Mutex – operacje git na głównym katalogu projektu

func (a *App) gitLock(pid string) *sync.Mutex {
	m, _ := gitLocks.LoadOrStore(pid, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func (a *App) worktreeDir(st State, taskID int) string {
	return filepath.Join(a.wsDir, ".worktrees", wsKey(st), fmt.Sprintf("task-%d", taskID))
}

func taskBranch(id int) string { return fmt.Sprintf("factory/task-%d", id) }

func currentBranch(dir string) string {
	out, err := gitRun(dir, "symbolic-ref", "--short", "HEAD")
	if err != nil {
		return "HEAD"
	}
	return strings.TrimSpace(out)
}

func commitIfDirty(dir, msg string) []skippedPath {
	if out, err := gitRun(dir, "status", "--porcelain"); err == nil && strings.TrimSpace(out) != "" {
		return gitCommit(dir, msg)
	}
	return nil
}

// commitDocsIfDirty – commit dokumentów orkiestratora w katalogu głównym (bez nowych plików spoza dokumentacji).
func commitDocsIfDirty(dir string) []skippedPath {
	if out, err := gitRun(dir, "status", "--porcelain"); err == nil && strings.TrimSpace(out) != "" {
		return gitCommitDocs(dir, "Fabryka: aktualizacja dokumentów")
	}
	return nil
}

func branchExists(dir, branch string) bool {
	_, err := gitRun(dir, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// ensureWorktree – zwraca katalog worktree zadania, tworząc go (od bieżącego stanu głównej gałęzi), gdy go nie ma.
func (a *App) ensureWorktree(pid string, taskID int) (string, error) {
	s := a.store(pid)
	st := s.Snapshot()
	t := st.Task(taskID)
	if t == nil {
		return "", fmt.Errorf("brak zadania #%d", taskID)
	}
	if t.Worktree != "" {
		if _, err := os.Stat(t.Worktree); err == nil {
			return t.Worktree, nil
		}
	}
	mu := a.gitLock(pid)
	mu.Lock()
	defer mu.Unlock()
	ws := a.workspace(st)
	dir := a.worktreeDir(st, taskID)
	branch := taskBranch(taskID)
	// niezacommitowane zmiany w głównym katalogu (np. SPEC.md/CLAUDE.md od orkiestratora) mają trafić do nowej gałęzi
	a.reportSkipped(pid, commitDocsIfDirty(ws))
	_, _ = gitRun(ws, "worktree", "prune")
	if _, err := os.Stat(dir); err == nil { // pozostałość po poprzednim uruchomieniu
		_, _ = gitRun(ws, "worktree", "remove", "--force", dir)
		_ = os.RemoveAll(dir)
	}
	_ = os.MkdirAll(filepath.Dir(dir), 0o755)
	var out string
	var err error
	if t.Branch != "" && branchExists(ws, t.Branch) {
		// katalog zniknął, ale gałąź z pracą zadania istnieje – odtwarzamy worktree na niej
		branch = t.Branch
		out, err = gitRun(ws, "worktree", "add", dir, branch)
	} else {
		out, err = gitRun(ws, "worktree", "add", "-B", branch, dir, "HEAD")
	}
	if err != nil {
		return "", fmt.Errorf("git worktree add: %s", trunc(strings.TrimSpace(out), 500))
	}
	s.Update(func(st *State) {
		if tt := st.Task(taskID); tt != nil {
			tt.Worktree, tt.Branch = dir, branch
		}
	})
	return dir, nil
}

// removeWorktreeLocked – usuwa katalog worktree i gałąź zadania (wymaga gitLock).
// Bez force gałąź jest kasowana tylko, gdy jest już scalona; zwraca true, gdy gałąź została zachowana.
func removeWorktreeLocked(ws, dir, branch string, force bool) (kept bool) {
	if dir != "" {
		_, _ = gitRun(ws, "worktree", "remove", "--force", dir)
		_ = os.RemoveAll(dir)
		_, _ = gitRun(ws, "worktree", "prune")
	}
	if branch != "" && branchExists(ws, branch) {
		flag := "-d"
		if force {
			flag = "-D"
		}
		if _, err := gitRun(ws, "branch", flag, branch); err != nil {
			return true
		}
	}
	return false
}

// dropWorktree – sprząta worktree zadania i czyści jego pola (tryb zostaje).
func (a *App) dropWorktree(pid string, taskID int, dir, branch string, force bool) (kept bool) {
	if dir == "" && branch == "" {
		return false
	}
	s := a.store(pid)
	mu := a.gitLock(pid)
	mu.Lock()
	kept = removeWorktreeLocked(a.workspace(s.Snapshot()), dir, branch, force)
	mu.Unlock()
	s.Update(func(st *State) {
		if tt := st.Task(taskID); tt != nil {
			tt.Worktree, tt.Conflicts = "", nil
			if !kept {
				tt.Branch = ""
			}
		}
	})
	return kept
}

// mergeTask – scala gałąź zadania z główną gałęzią projektu i sprząta worktree.
// Przy konflikcie przerywa scalanie w katalogu głównym, a w worktree zadania rozpoczyna scalanie
// głównej gałęzi (znaczniki konfliktów zostają w plikach) – rozwiązuje je developer. Zwraca listę plików z konfliktem.
func (a *App) mergeTask(pid string, taskID int) ([]string, error) {
	st := a.store(pid).Snapshot()
	t := st.Task(taskID)
	ws := a.workspace(st)
	mu := a.gitLock(pid)
	mu.Lock()
	defer mu.Unlock()
	msg := fmt.Sprintf("#%d %s", t.ID, t.Title)
	a.reportSkipped(pid, commitIfDirty(t.Worktree, msg))
	a.reportSkipped(pid, commitDocsIfDirty(ws))
	out, err := gitRun(ws, "merge", "--no-ff", "-m", msg, t.Branch)
	if err != nil {
		files := conflictFiles(ws)
		_, _ = gitRun(ws, "merge", "--abort")
		if len(files) == 0 {
			return nil, fmt.Errorf("git merge: %s", trunc(strings.TrimSpace(out), 500))
		}
		head, _ := gitRun(ws, "rev-parse", "HEAD")
		_, _ = gitRun(t.Worktree, "merge", "--no-ff", "--no-commit", strings.TrimSpace(head))
		if wt := conflictFiles(t.Worktree); len(wt) > 0 {
			files = wt
		}
		return files, nil
	}
	removeWorktreeLocked(ws, t.Worktree, t.Branch, false)
	return nil, nil
}

func conflictFiles(dir string) []string {
	out, _ := gitRun(dir, "diff", "--name-only", "--diff-filter=U")
	var files []string
	for _, l := range strings.Split(out, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			files = append(files, l)
		}
	}
	return files
}

// hasConflictMarkers – czy w plikach zostały znaczniki konfliktu.
func hasConflictMarkers(dir string, files []string) bool {
	for _, f := range files {
		h, err := os.Open(filepath.Join(dir, f))
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(h)
		sc.Buffer(make([]byte, 64*1024), 4*1024*1024)
		found := false
		for sc.Scan() {
			l := sc.Text()
			if strings.HasPrefix(l, "<<<<<<< ") || strings.HasPrefix(l, ">>>>>>> ") {
				found = true
				break
			}
		}
		h.Close()
		if found {
			return true
		}
	}
	return false
}

// worktreeNote – część promptu etapu dla zadania realizowanego w osobnym worktree.
func worktreeNote(t *Task, base string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "\n\n## Repozytorium (osobny worktree)\nPracujesz w osobnym git worktree tego zadania (gałąź `%s`, odgałęziona od `%s`). "+
		"Inne zadania są realizowane równolegle w swoich katalogach – nie zaglądaj do nich i nie przełączaj gałęzi. "+
		"Nie commituj – Fabryka robi commit po każdym etapie i scala gałąź po zakończeniu zadania. "+
		"Zależności (node_modules, .venv itp.) nie są współdzielone – zainstaluj je w tym katalogu, jeśli są potrzebne.\n"+
		"Nie twórz plików poza tym katalogiem. Jeśli zadanie musi utworzyć duże dane lub środowisko w GŁÓWNYM katalogu projektu "+
		"(współdzielony venv, modele, cache), dopisz ich wzorzec od razu w dwóch miejscach: do .gitignore w tej gałęzi oraz do pliku "+
		"`$(git rev-parse --git-common-dir)/info/exclude` (działa od razu w katalogu głównym, zanim gałąź zostanie scalona) – i wspomnij o tym w podsumowaniu.\n"+
		"Zmiany tego zadania: `git diff %s...HEAD` (wcześniejsze etapy) oraz `git status` / `git diff` (bieżące).\n", t.Branch, base, base)
	if len(t.Conflicts) > 0 {
		fmt.Fprintf(&sb, "\n## ⚠ Konflikt scalania – do rozwiązania w pierwszej kolejności\n"+
			"W międzyczasie do `%s` trafiły zmiany z innych zadań. W katalogu trwa scalanie (`git merge`) i są konflikty w plikach:\n", base)
		for _, f := range t.Conflicts {
			fmt.Fprintf(&sb, "- %s\n", f)
		}
		sb.WriteString("Rozwiąż wszystkie konflikty (usuń znaczniki <<<<<<< ======= >>>>>>>, zachowując zmiany z obu stron zgodnie z ich intencją), " +
			"zbuduj projekt i uruchom testy. Nie rób `git merge --abort` ani commita – Fabryka zakończy scalanie po Twoim etapie.\n")
	}
	return sb.String()
}
