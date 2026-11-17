package main

import "time"

// Auto-kompakt sesji orkiestratora przed wygaśnięciem cache promptu.
// Claude CLI trzyma cache promptu przez 1 h od ostatniego użycia (zmierzone na runach: przerwy do ~40 min – mały zapis
// do cache, po 2,5 h+ – cały kontekst zapisywany od nowa). Wznowienie dużej sesji po wygaśnięciu kosztuje zapis CAŁEJ
// historii po pełnej cenie. Gdy opcja jest włączona, 5 min przed wygaśnięciem orkiestrator – jeszcze na ciepłym cache –
// zapisuje notatki (docs/ORCHESTRATOR_NOTES.md) i sesja jest zamykana; kolejna wiadomość startuje małą, świeżą sesję.
// To samo dzieje się wcześniej, gdy Windows za chwilę uśpi komputer (uśpiony komputer nie wykonałby kompaktu).

const (
	cacheTTL         = time.Hour
	cacheCompactLead = 5 * time.Minute
	// mniejsze sesje nie są kompaktowane – ich zimne wznowienie jest tanie, a rozmowa zostaje w całości
	cacheCompactMinContext = 30_000
)

// compactable – sesja nadaje się do kompaktu: istnieje, orkiestrator bezczynny, kontekst duży, cache jeszcze ciepły
// (bez ostatniej minuty, żeby wywołanie zdążyło w niego trafić).
func compactable(p Project, now time.Time) bool {
	if p.OrchSession == "" || p.OrchLastAt == 0 || p.Busy != "" || p.OrchContextTokens < cacheCompactMinContext {
		return false
	}
	return now.Sub(time.Unix(p.OrchLastAt, 0)) < cacheTTL-time.Minute
}

// cacheCompactDue – ostatnie 5 min życia cache.
func cacheCompactDue(p Project, now time.Time) bool {
	return compactable(p, now) && now.Sub(time.Unix(p.OrchLastAt, 0)) >= cacheTTL-cacheCompactLead
}

// sleepCompactLead – na tyle przed uśpieniem komputera przez Windows robiony jest kompakt (zapis notatek trwa 1–2 min).
const sleepCompactLead = 4 * time.Minute

// preSleepDue – Windows niedługo uśpi komputer (brak ruchu myszy/klawiatury), a uśpiony komputer nie zrobi kompaktu
// w 55. minucie – rano kolejna wiadomość wczytałaby całą sesję od nowa. sleepAfter = 0 → usypianie wyłączone/nieznane.
func preSleepDue(p Project, now time.Time, userIdle, sleepAfter time.Duration) bool {
	return sleepAfter > sleepCompactLead && userIdle >= sleepAfter-sleepCompactLead && compactable(p, now)
}

func (a *App) cacheCompactLoop() {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for range t.C {
		cfg := a.config()
		if !cfg.AutoCompactCache {
			continue
		}
		// gdy "nie usypiaj" trzyma komputer (agenci pracują), uśpienie nie grozi
		var idle, sleepAfter time.Duration
		if !(cfg.KeepAwake && a.agentsWorking()) {
			idle, sleepAfter = userIdle(), sleepTimeout()
		}
		now := time.Now()
		for _, s := range a.allStores() {
			p := s.Snapshot().Project
			switch {
			case cacheCompactDue(p, now):
				go a.autoCompact(p.ID, "auto-kompakt 5 min przed wygaśnięciem cache", func(p Project) bool { return cacheCompactDue(p, time.Now()) })
			case preSleepDue(p, now, idle, sleepAfter):
				go a.autoCompact(p.ID, "auto-kompakt przed uśpieniem komputera", func(p Project) bool { return compactable(p, time.Now()) })
			}
		}
	}
}

func (a *App) autoCompact(pid, reason string, due func(Project) bool) {
	mu := a.orchLock(pid)
	if !mu.TryLock() { // orkiestrator właśnie pracuje – i tak odświeża cache
		return
	}
	defer mu.Unlock()
	s := a.store(pid)
	if s == nil || !a.config().AutoCompactCache || !due(s.Snapshot().Project) {
		return
	}
	a.rotateOrchestrator(pid, true, reason)
}
