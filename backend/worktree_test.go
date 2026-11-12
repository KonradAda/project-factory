package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func newTestProject(t *testing.T) (*App, string, string) {
	t.Helper()
	root := t.TempDir()
	a := NewApp(root)
	ws := filepath.Join(a.wsDir, "demo")
	if err := os.MkdirAll(ws, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := gitRun(ws, "init", "-q", "-b", "main"); err != nil {
		t.Fatal(out)
	}
	write(t, filepath.Join(ws, "app.txt"), "linia 1\nlinia 2\nlinia 3\n")
	gitCommit(ws, "init")
	st := &State{Project: Project{ID: "p1", Workspace: "demo", MaxParallel: 2}}
	st.NewTask("A", "", nil, "developer", nil).Mode = modeWorktree
	st.NewTask("B", "", nil, "developer", nil).Mode = modeWorktree
	a.stores["p1"] = &ProjectStore{st: st, path: filepath.Join(root, "data", "state.json"), app: a}
	return a, "p1", ws
}

func write(t *testing.T, p, s string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestWorktreeMergeAndConflict(t *testing.T) {
	a, pid, ws := newTestProject(t)

	wtA, err := a.ensureWorktree(pid, 1)
	if err != nil {
		t.Fatal(err)
	}
	wtB, err := a.ensureWorktree(pid, 2)
	if err != nil {
		t.Fatal(err)
	}
	if wtA == wtB || !strings.Contains(wtA, ".worktrees") {
		t.Fatalf("złe katalogi worktree: %s %s", wtA, wtB)
	}

	// oba zadania zmieniają tę samą linię
	write(t, filepath.Join(wtA, "app.txt"), "linia 1\nlinia 2 – A\nlinia 3\n")
	write(t, filepath.Join(wtB, "app.txt"), "linia 1\nlinia 2 – B\nlinia 3\n")
	write(t, filepath.Join(wtB, "b.txt"), "plik B\n")

	// A scala się czysto, worktree i gałąź znikają
	if c, err := a.mergeTask(pid, 1); err != nil || len(c) > 0 {
		t.Fatalf("merge A: %v %v", c, err)
	}
	if _, err := os.Stat(wtA); !os.IsNotExist(err) {
		t.Fatal("worktree A nie został usunięty")
	}
	if branchExists(ws, taskBranch(1)) {
		t.Fatal("gałąź A nie została usunięta")
	}

	// B ma konflikt: główny katalog nietknięty, w worktree B trwa scalanie ze znacznikami
	c, err := a.mergeTask(pid, 2)
	if err != nil || len(c) != 1 || c[0] != "app.txt" {
		t.Fatalf("merge B: %v %v", c, err)
	}
	if b, _ := os.ReadFile(filepath.Join(ws, "app.txt")); !strings.Contains(string(b), "– A") || strings.Contains(string(b), "<<<<<<<") {
		t.Fatalf("główny katalog zmieniony: %s", b)
	}
	if out, _ := gitRun(ws, "status", "--porcelain"); strings.TrimSpace(out) != "" {
		t.Fatalf("główny katalog brudny po przerwanym scalaniu: %s", out)
	}
	if !hasConflictMarkers(wtB, c) {
		t.Fatal("brak znaczników konfliktu w worktree B")
	}

	// developer rozwiązuje konflikt, Fabryka commituje (kończy scalanie) i scala ponownie
	write(t, filepath.Join(wtB, "app.txt"), "linia 1\nlinia 2 – A i B\nlinia 3\n")
	if hasConflictMarkers(wtB, c) {
		t.Fatal("znaczniki po rozwiązaniu")
	}
	gitCommit(wtB, "rozwiązanie")
	if c, err := a.mergeTask(pid, 2); err != nil || len(c) > 0 {
		t.Fatalf("merge B po rozwiązaniu: %v %v", c, err)
	}
	b, _ := os.ReadFile(filepath.Join(ws, "app.txt"))
	if !strings.Contains(string(b), "A i B") {
		t.Fatalf("brak zmian B w głównym katalogu: %s", b)
	}
	if _, err := os.Stat(filepath.Join(ws, "b.txt")); err != nil {
		t.Fatal("brak pliku b.txt po scaleniu")
	}
	if out, _ := gitRun(ws, "worktree", "list"); strings.Count(strings.TrimSpace(out), "\n") != 0 {
		t.Fatalf("zostały worktree: %s", out)
	}
}

func TestDropWorktreeCancelled(t *testing.T) {
	a, pid, ws := newTestProject(t)
	wt, err := a.ensureWorktree(pid, 1)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(wt, "x.txt"), "x")
	gitCommit(wt, "praca")
	st := a.store(pid).Snapshot()
	tk := st.Task(1)
	// bez force niescalona gałąź zostaje
	if kept := a.dropWorktree(pid, 1, tk.Worktree, tk.Branch, false); !kept {
		t.Fatal("niescalona gałąź powinna zostać")
	}
	if _, err := os.Stat(wt); !os.IsNotExist(err) {
		t.Fatal("katalog worktree nie został usunięty")
	}
	// force usuwa gałąź
	if kept := a.dropWorktree(pid, 1, "", tk.Branch, true); kept || branchExists(ws, tk.Branch) {
		t.Fatal("gałąź nie została usunięta")
	}
}

func TestPickTasks(t *testing.T) {
	st := &State{}
	for i := 0; i < 4; i++ {
		st.NewTask("t", "", nil, "developer", nil)
	}
	// n=1, nowe zadania – jedno, w katalogu projektu
	if p := pickTasks(st, candidates(st, nil), map[int]bool{}, 1); len(p) != 1 {
		t.Fatalf("n=1: %d", len(p))
	}
	// n=3 – trzy naraz
	if p := pickTasks(st, candidates(st, nil), map[int]bool{}, 3); len(p) != 3 {
		t.Fatalf("n=3: %d", len(p))
	}
	// zadanie inplace w toku blokuje inne
	st.Task(1).Mode = modeInPlace
	if p := pickTasks(st, candidates(st, map[int]bool{1: true}), map[int]bool{1: true}, 3); len(p) != 0 {
		t.Fatalf("inplace w toku: %d", len(p))
	}
	// rozpoczęte zadanie inplace czeka, aż skończą się inne, i nie przepuszcza nowych
	st.Task(2).Mode = modeWorktree
	if p := pickTasks(st, candidates(st, map[int]bool{2: true}), map[int]bool{2: true}, 3); len(p) != 0 {
		t.Fatalf("inplace czeka: %d", len(p))
	}
	// odłożone zadanie nie jest brane
	st.Task(3).Held = true
	for _, c := range candidates(st, nil) {
		if c.ID == 3 {
			t.Fatal("odłożone zadanie wśród kandydatów")
		}
	}
	st.Task(3).Held = false
	// zależności
	st.Task(4).DependsOn = []int{3}
	for _, c := range candidates(st, nil) {
		if c.ID == 4 {
			t.Fatal("zadanie z niespełnioną zależnością")
		}
	}
}
