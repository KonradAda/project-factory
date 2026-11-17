package main

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestBackgroundJobWakesOrchestrator(t *testing.T) {
	// katalog sprzątany "best effort": Windows chwilę trzyma blokadę po zakończonym procesie PowerShella
	root, err := os.MkdirTemp("", "factory-jobs-")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { time.Sleep(time.Second); _ = os.RemoveAll(root) }()
	a := NewApp(root)
	if err := a.Load(); err != nil {
		t.Fatal(err)
	}
	s, err := a.CreateProject("Test zadań", "pomysł", ProjectProfile{})
	if err != nil {
		t.Fatal(err)
	}
	pid := s.Snapshot().Project.ID
	woke := make(chan string, 1)
	old := jobWake
	jobWake = func(_ *App, _ string, prompt string) { woke <- prompt }
	defer func() { jobWake = old }()

	var note string
	s.Update(func(st *State) {
		note = a.applyActionForTest(st, Action{Type: "run_background", Title: "próba", Command: "Write-Output 'linia-z-logu'; exit 3", Then: "sprawdź wynik"})
	})
	if !strings.Contains(note, "uruchomiono w tle") {
		t.Fatalf("notatka: %q", note)
	}
	select {
	case p := <-woke:
		for _, want := range []string{"[ZADANIE W TLE ZAKOŃCZONE]", "linia-z-logu", "kod wyjścia 3", "sprawdź wynik"} {
			if !strings.Contains(p, want) {
				t.Errorf("brak %q w wiadomości do orkiestratora:\n%s", want, p)
			}
		}
	case <-time.After(60 * time.Second):
		t.Fatal("orkiestrator nie został obudzony")
	}
	st := s.Snapshot()
	if len(st.Jobs) != 1 || st.Jobs[0].Status != "failed" || st.Jobs[0].ExitCode != 3 {
		t.Fatalf("stan zadania: %+v", st.Jobs[0])
	}
	if !strings.Contains(tailFile(a.jobLogPath(pid, st.Jobs[0].ID), 5), "linia-z-logu") {
		t.Error("brak wyjścia w logu")
	}
}

func (a *App) applyActionForTest(st *State, act Action) string {
	note, _ := a.applyAction(st, act)
	return note
}
