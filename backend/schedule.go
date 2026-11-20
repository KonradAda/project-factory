package main

// Zadania z terminem („nie wcześniej niż”): Task.NotBefore (unix). Do terminu silnik ich nie bierze – ani zadań od nich
// zależnych. Gdy poza nimi nie ma już pracy, etap kończy się normalnie (podsumowanie, faza "done"), a zegar
// scheduleLoop w dniu terminu sam wznawia projekt.

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

var notBeforeLayouts = []string{
	"2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02",
	"02.01.2006 15:04", "02.01.2006", "02.01.06 15:04", "02.01.06",
}

// parseNotBefore – termin w czasie lokalnym; samą datę traktujemy jako początek dnia.
func parseNotBefore(s string) (int64, error) {
	s = strings.TrimSpace(s)
	for _, l := range notBeforeLayouts {
		if t, err := time.ParseInLocation(l, s, time.Local); err == nil {
			return t.Unix(), nil
		}
	}
	return 0, fmt.Errorf("nieprawidłowy termin %q (oczekiwane RRRR-MM-DD albo RRRR-MM-DD GG:MM)", s)
}

func fmtNotBefore(ts int64) string {
	t := time.Unix(ts, 0)
	if t.Hour() == 0 && t.Minute() == 0 {
		return t.Format("02.01.2006")
	}
	return t.Format("02.01.2006 15:04")
}

func isOpen(t *Task) bool { return t.Status != "done" && t.Status != "cancelled" }

// deferredTasks – otwarte zadania czekające na termin oraz zadania (pośrednio) od nich zależne.
func deferredTasks(st *State, now time.Time) map[int]bool {
	out := map[int]bool{}
	state := map[int]int{} // 0 nieodwiedzone, 1 w toku (cykl), 2 gotowe
	var visit func(t *Task) bool
	visit = func(t *Task) bool {
		switch state[t.ID] {
		case 1:
			return false
		case 2:
			return out[t.ID]
		}
		state[t.ID] = 1
		d := isOpen(t) && t.NotBefore > now.Unix()
		for _, id := range t.DependsOn {
			if dep := st.Task(id); dep != nil && isOpen(dep) && visit(dep) {
				d = true
			}
		}
		d = d && isOpen(t)
		state[t.ID] = 2
		out[t.ID] = d
		return d
	}
	for _, t := range st.Tasks {
		visit(t)
	}
	for id, d := range out {
		if !d {
			delete(out, id)
		}
	}
	return out
}

// hasWorkNow – czy są otwarte zadania poza czekającymi na termin.
func hasWorkNow(st *State, now time.Time) bool {
	deferred := deferredTasks(st, now)
	for _, t := range st.Tasks {
		if isOpen(t) && !deferred[t.ID] {
			return true
		}
	}
	return false
}

func scheduledNote(st *State, now time.Time) string {
	var parts []string
	for _, t := range st.Tasks {
		if isOpen(t) && t.NotBefore > now.Unix() {
			parts = append(parts, fmt.Sprintf("#%d „%s” (od %s)", t.ID, t.Title, fmtNotBefore(t.NotBefore)))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	return "⏰ Zaplanowane na później: " + strings.Join(parts, ", ") + ". Wystartuję je automatycznie w terminie (Fabryka musi wtedy działać)."
}

// ---- zegar ----

var schedFired sync.Map // "pid/tid@notBefore" -> struct{}

// scheduleKick – start pętli silnika (w testach podmieniany, żeby nie uruchamiać agentów).
var scheduleKick = func(a *App, pid string) { a.engine.Ensure(pid) }

// scheduleLoop – co 30 s (zegar ścienny: działa też po uśpieniu komputera) wznawia projekty, którym nadszedł termin zadania.
func (a *App) scheduleLoop() {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for range tick.C {
		a.checkSchedules(time.Now())
	}
}

func (a *App) checkSchedules(now time.Time) {
	for _, s := range a.allStores() {
		st := s.Snapshot()
		pid := st.Project.ID
		var due []*Task
		for _, t := range candidates(&st, nil) {
			fresh := t.Stage == 0 && t.Attempts == 0 && t.Mode == ""
			if t.NotBefore > 0 && t.NotBefore <= now.Unix() && fresh {
				key := fmt.Sprintf("%s/%d@%d", pid, t.ID, t.NotBefore)
				if _, done := schedFired.LoadOrStore(key, struct{}{}); !done {
					due = append(due, t)
				}
			}
		}
		if len(due) == 0 {
			continue
		}
		var names []string
		for _, t := range due {
			names = append(names, fmt.Sprintf("#%d „%s”", t.ID, t.Title))
		}
		list := strings.Join(names, ", ")
		switch st.Project.Phase {
		case "done", "running":
			s.Update(func(st *State) {
				st.Project.Phase, st.Project.Waiting = "running", false
				st.AddMessage("system", "⏰ Nadszedł termin zadania "+list+" – startuję.", 0, "")
			})
			scheduleKick(a, pid)
		default: // wywiad, plan do akceptacji, pauza – nie ruszamy bez użytkownika
			s.Update(func(st *State) {
				st.AddMessage("system", "⏰ Nadszedł termin zadania "+list+". Projekt jest wstrzymany – kliknij „Kontynuuj”, żeby je wykonać.", 0, "")
			})
		}
	}
}
