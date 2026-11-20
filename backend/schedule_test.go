package main

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestParseNotBefore(t *testing.T) {
	want := time.Date(2026, 11, 26, 0, 0, 0, 0, time.Local).Unix()
	for _, s := range []string{"2026-11-26", "26.11.2026", "26.11.26", " 2026-11-26 00:00 "} {
		if got, err := parseNotBefore(s); err != nil || got != want {
			t.Errorf("parseNotBefore(%q) = %d, %v; chcę %d", s, got, err, want)
		}
	}
	if got, _ := parseNotBefore("2026-11-26 08:30"); got != want+8*3600+30*60 {
		t.Errorf("godzina nie została uwzględniona: %d", got)
	}
	if _, err := parseNotBefore("po 26 listopada"); err == nil {
		t.Error("oczekiwano błędu dla nieprawidłowego terminu")
	}
}

func TestScheduledTasksAreDeferred(t *testing.T) {
	st := &State{}
	now := time.Now()
	a := st.NewTask("zwykłe", "", nil, "developer", nil)
	later := st.NewTask("sprzątanie kopii", "", nil, "developer", nil)
	later.NotBefore = now.Add(48 * time.Hour).Unix()
	dep := st.NewTask("po sprzątaniu", "", nil, "developer", []int{later.ID})

	ids := func(ts []*Task) (out []int) {
		for _, t := range ts {
			out = append(out, t.ID)
		}
		return
	}
	if c := ids(candidates(st, nil)); len(c) != 1 || c[0] != a.ID {
		t.Fatalf("kandydaci przed terminem: %v", c)
	}
	d := deferredTasks(st, now)
	if !d[later.ID] || !d[dep.ID] || d[a.ID] {
		t.Fatalf("odłożone do terminu: %v", d)
	}
	if !hasWorkNow(st, now) {
		t.Fatal("zadanie bez terminu to praca na teraz")
	}
	a.Status = "done"
	if hasWorkNow(st, now) || !hasOpenTasks(st) {
		t.Fatal("zostały tylko zadania z terminem – etap może się zakończyć")
	}
	if note := scheduledNote(st, now); !strings.Contains(note, "#2") || strings.Contains(note, "#3") {
		t.Fatalf("zła notka: %q", note)
	}
	if c := ids(candidates(st, nil)); len(c) != 0 {
		t.Fatalf("nic nie powinno startować przed terminem: %v", c)
	}
	// po terminie zadanie jest normalnym kandydatem
	later.NotBefore = now.Add(-time.Minute).Unix()
	if c := ids(candidates(st, nil)); len(c) != 1 || c[0] != later.ID {
		t.Fatalf("kandydaci po terminie: %v", c)
	}
}

func TestCheckSchedulesResumesDoneProject(t *testing.T) {
	root := t.TempDir()
	a := NewApp(root)
	st := &State{Project: Project{ID: "p1", Phase: "done"}}
	task := st.NewTask("sprzątanie kopii", "", nil, "developer", nil)
	task.NotBefore = time.Now().Add(time.Hour).Unix()
	a.stores["p1"] = &ProjectStore{st: st, path: filepath.Join(root, "data", "state.json"), app: a}

	var kicked []string
	old := scheduleKick
	scheduleKick = func(_ *App, pid string) { kicked = append(kicked, pid) }
	defer func() { scheduleKick = old }()

	a.checkSchedules(time.Now())
	if len(kicked) != 0 || a.store("p1").Snapshot().Project.Phase != "done" {
		t.Fatal("przed terminem projekt nie powinien ruszyć")
	}

	// zegar przesunięty za termin – candidates() liczy z time.Now(), więc przesuwamy termin
	a.store("p1").Update(func(st *State) { st.Task(task.ID).NotBefore = time.Now().Add(-time.Minute).Unix() })
	a.checkSchedules(time.Now())
	snap := a.store("p1").Snapshot()
	if len(kicked) != 1 || snap.Project.Phase != "running" {
		t.Fatalf("projekt powinien ruszyć: kicked=%v faza=%s", kicked, snap.Project.Phase)
	}
	if m := snap.Messages[len(snap.Messages)-1].Text; !strings.Contains(m, "Nadszedł termin zadania #1") {
		t.Fatalf("brak komunikatu: %q", m)
	}
	a.checkSchedules(time.Now())
	if len(kicked) != 1 {
		t.Fatal("ten sam termin nie powinien uruchamiać projektu ponownie")
	}
}

func TestCheckSchedulesPausedProjectOnlyInforms(t *testing.T) {
	root := t.TempDir()
	a := NewApp(root)
	st := &State{Project: Project{ID: "p2", Phase: "paused"}}
	st.NewTask("x", "", nil, "developer", nil).NotBefore = time.Now().Add(-time.Minute).Unix()
	a.stores["p2"] = &ProjectStore{st: st, path: filepath.Join(root, "data", "state.json"), app: a}
	old := scheduleKick
	scheduleKick = func(_ *App, pid string) { t.Fatal("wstrzymany projekt nie może ruszyć sam") }
	defer func() { scheduleKick = old }()

	a.checkSchedules(time.Now())
	snap := a.store("p2").Snapshot()
	if snap.Project.Phase != "paused" || !strings.Contains(snap.Messages[len(snap.Messages)-1].Text, "Kontynuuj") {
		t.Fatalf("faza=%s wiadomości=%v", snap.Project.Phase, snap.Messages)
	}
}

func TestUpdateTaskNotBeforeAction(t *testing.T) {
	a := NewApp(t.TempDir())
	st := &State{Project: Project{ID: "p3", Phase: "running"}}
	res, _ := a.applyAction(st, Action{Type: "add_task", Title: "sprzątanie", NotBefore: "2026-11-27"})
	tk := st.Task(1)
	if tk == nil || tk.NotBefore != time.Date(2026, 11, 27, 0, 0, 0, 0, time.Local).Unix() || !strings.Contains(res, "27.11.2026") {
		t.Fatalf("add_task z terminem: %q %+v", res, tk)
	}
	a.applyAction(st, Action{Type: "update_task", ID: 1, NotBefore: "none"})
	if tk.NotBefore != 0 {
		t.Fatal("\"none\" powinno usunąć termin")
	}
}
