package main

import (
	"testing"
	"time"
)

func TestWakeSchedulerPicksEarliestFutureTime(t *testing.T) {
	if !wakeSupported() {
		t.Skip("budzik tylko na Windows")
	}
	w := newWakeScheduler()
	later := time.Now().Add(3 * time.Hour).Truncate(time.Second)
	sooner := time.Now().Add(2 * time.Hour).Truncate(time.Second)
	defer func() { w.clear("a"); w.clear("b"); w.clear("past") }()

	w.set("a", later)
	if got := w.status().Scheduled; got != later.Unix() {
		t.Fatalf("budzik %d, oczekiwano %d", got, later.Unix())
	}
	w.set("b", sooner)
	if got := w.status().Scheduled; got != sooner.Unix() {
		t.Fatal("budzik powinien przejść na wcześniejszy termin")
	}
	w.set("past", time.Now().Add(-time.Minute))
	if got := w.status().Scheduled; got != sooner.Unix() {
		t.Fatal("termin z przeszłości nie może ustawić budzika")
	}
	w.clear("b")
	if got := w.status().Scheduled; got != later.Unix() {
		t.Fatal("po wycofaniu wcześniejszego terminu budzik wraca na późniejszy")
	}
	w.clear("a")
	if got := w.status().Scheduled; got != 0 {
		t.Fatal("bez terminów nie ma budzika")
	}
}

func TestWakeTimerFires(t *testing.T) {
	if !wakeSupported() {
		t.Skip("budzik tylko na Windows")
	}
	w := newWakeScheduler()
	ch := w.firedChan()
	w.set(wakeTestKey, time.Now().Add(1500*time.Millisecond))
	select {
	case <-ch:
	case <-time.After(10 * time.Second):
		t.Fatal("budzik nie zadziałał")
	}
	st := w.status()
	if st.LastFired == 0 || !st.LastTest || st.Scheduled != 0 {
		t.Fatalf("stan po teście: %+v", st)
	}
}
