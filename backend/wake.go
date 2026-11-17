package main

import (
	"log"
	"sort"
	"sync"
	"time"
)

// Budzik po limicie: gdy projekt czeka na odnowienie limitu, Fabryka ustawia systemowy budzik (Windows wake timer)
// na kilka minut po odnowieniu – komputer może zasnąć albo przejść w hibernację, a Windows sam go wybudzi.
// Jeden budzik systemowy na całą Fabrykę, ustawiony na najwcześniejszy termin spośród czekających projektów.

// wakeAfterReset – o ile po odnowieniu limitu budzić komputer (czekanie i tak kończy się minutę po odnowieniu).
const wakeAfterReset = time.Minute

type wakeScheduler struct {
	mu        sync.Mutex
	want      map[string]time.Time // klucz: id projektu albo "test"
	armedAt   time.Time
	cancel    func()
	lastFired time.Time
	lastKey   string
	fired     chan struct{} // zamykany przy każdym zadziałaniu budzika (i podmieniany na nowy)
	kick      chan struct{} // sygnał dla pętli blokady usypiania: sprawdź stan od razu
}

func newWakeScheduler() *wakeScheduler {
	return &wakeScheduler{want: map[string]time.Time{}, fired: make(chan struct{}), kick: make(chan struct{}, 1)}
}

// set / clear – zgłoszenie i wycofanie terminu wybudzenia.
func (w *wakeScheduler) set(key string, at time.Time) {
	w.mu.Lock()
	w.want[key] = at
	w.rearmLocked()
	w.mu.Unlock()
}

func (w *wakeScheduler) clear(key string) {
	w.mu.Lock()
	if _, ok := w.want[key]; ok {
		delete(w.want, key)
		w.rearmLocked()
	}
	w.mu.Unlock()
}

// firedChan – kanał zamykany przy najbliższym zadziałaniu budzika (do select w pętli czekania).
func (w *wakeScheduler) firedChan() <-chan struct{} {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.fired
}

// poke – poproś pętlę blokady usypiania o natychmiastowe sprawdzenie (np. po wznowieniu pracy).
func (w *wakeScheduler) poke() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

func (w *wakeScheduler) earliestLocked() (string, time.Time) {
	keys := make([]string, 0, len(w.want))
	for k := range w.want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var bestKey string
	var best time.Time
	now := time.Now()
	for _, k := range keys {
		t := w.want[k]
		if !t.After(now) {
			continue // termin minął – budzik w przeszłości odpaliłby natychmiast (i w kółko)
		}
		if best.IsZero() || t.Before(best) {
			bestKey, best = k, t
		}
	}
	return bestKey, best
}

func (w *wakeScheduler) rearmLocked() {
	key, at := w.earliestLocked()
	if at.Equal(w.armedAt) && (w.cancel != nil) == !at.IsZero() {
		return
	}
	if w.cancel != nil {
		w.cancel()
		w.cancel = nil
	}
	w.armedAt = time.Time{}
	if at.IsZero() {
		return
	}
	cancel, err := armWakeTimer(at, func() { w.onFire(key, at) })
	if err != nil {
		log.Printf("wake timer: failed to set for %s: %v", at.Format("15:04"), err)
		return
	}
	w.cancel, w.armedAt = cancel, at
	log.Printf("wake timer: computer will wake at %s (%s)", at.Format("2006-01-02 15:04"), key)
}

func (w *wakeScheduler) onFire(key string, at time.Time) {
	keepSystemUpBriefly() // wybudzony budzikiem system mógłby od razu zasnąć z powrotem
	log.Printf("wake timer: fired, computer woken (%s, due %s)", key, at.Format("15:04"))
	w.mu.Lock()
	w.lastFired, w.lastKey = time.Now(), key
	if w.armedAt.Equal(at) {
		w.cancel, w.armedAt = nil, time.Time{}
	}
	if key == wakeTestKey {
		delete(w.want, key)
	}
	close(w.fired)
	w.fired = make(chan struct{})
	w.rearmLocked()
	w.mu.Unlock()
	w.poke()
}

const wakeTestKey = "test"

// wakeStatus – stan budzika dla Ustawień.
type wakeStatus struct {
	Supported bool  `json:"supported"`
	AllowedAC bool  `json:"allowedAC"` // Windows: "Zezwalaj na czasomierze wznawiania" na zasilaczu
	AllowedDC bool  `json:"allowedDC"` // ... i na baterii
	Scheduled int64 `json:"scheduled"` // unix sec najbliższego wybudzenia, 0 = brak
	LastFired int64 `json:"lastFired"` // unix sec ostatniego wybudzenia budzikiem, 0 = jeszcze nie
	LastTest  bool  `json:"lastTest"`  // ostatnie wybudzenie było testowe
}

func (w *wakeScheduler) status() wakeStatus {
	ac, dc := wakeTimersAllowed()
	w.mu.Lock()
	defer w.mu.Unlock()
	st := wakeStatus{Supported: wakeSupported(), AllowedAC: ac, AllowedDC: dc, LastTest: w.lastKey == wakeTestKey}
	if !w.armedAt.IsZero() {
		st.Scheduled = w.armedAt.Unix()
	}
	if !w.lastFired.IsZero() {
		st.LastFired = w.lastFired.Unix()
	}
	return st
}
