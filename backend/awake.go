package main

import (
	"log"
	"runtime"
	"time"
)

// agentsWorking – czy jakiś agent pracuje: trwa uruchomienie Claude albo pętla realizacji działa
// i nie czeka na odnowienie limitu (krótkie przerwy między etapami też się liczą).
func (a *App) agentsWorking() bool {
	for _, s := range a.allStores() {
		running, pid, limited := false, "", false
		s.Read(func(st *State) {
			pid, limited = st.Project.ID, st.Project.PausedUntil > 0
			for _, r := range st.Runs {
				if r.Status == "running" {
					running = true
					return
				}
			}
		})
		if running || (!limited && a.engine.IsRunning(pid)) {
			return true
		}
	}
	return false
}

// keepAwakeLoop – pilnuje, żeby komputer nie zasnął (opcjonalnie: ekran nie zgasł), dopóki agenci pracują.
// Gdy praca stanie (limit, wstrzymanie, koniec zadań), blokada jest zwalniana i obowiązują zwykłe ustawienia zasilania.
func (a *App) keepAwakeLoop() {
	runtime.LockOSThread() // stan SetThreadExecutionState jest przypisany do wątku
	defer runtime.UnlockOSThread()
	var curSystem, curDisplay bool
	apply := func() {
		cfg := a.config()
		system := cfg.KeepAwake && a.agentsWorking()
		// Modern Standby: wygaszenie ekranu = wstrzymanie systemu, więc ekran musi zostać włączony
		display := system && (cfg.KeepDisplayOn || modernStandby())
		if system == curSystem && display == curDisplay {
			return
		}
		setAwake(system, display)
		curSystem, curDisplay = system, display
		switch {
		case display:
			log.Println("power: agents working – system sleep and display off blocked")
		case system:
			log.Println("power: agents working – system sleep blocked")
		default:
			log.Println("power: agents idle – normal power settings")
		}
	}
	apply()
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-tick.C:
		case <-a.wake.kick: // wybudzenie budzikiem / wznowienie pracy – nie czekaj 15 s
		}
		apply()
	}
}
