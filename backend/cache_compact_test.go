package main

import (
	"testing"
	"time"
)

func TestCacheCompactDue(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	base := Project{OrchSession: "s", OrchContextTokens: 87_000}
	at := func(ago time.Duration) Project { p := base; p.OrchLastAt = now.Add(-ago).Unix(); return p }
	cases := []struct {
		name string
		p    Project
		want bool
	}{
		{"świeży cache", at(10 * time.Minute), false},
		{"tuż przed oknem", at(54*time.Minute + 50*time.Second), false},
		{"5 min do końca", at(55 * time.Minute), true},
		{"2 min do końca", at(58 * time.Minute), true},
		{"ostatnia minuta – za późno", at(59*time.Minute + 10*time.Second), false},
		{"cache wygasł", at(2 * time.Hour), false},
		{"brak sesji", func() Project { p := at(56 * time.Minute); p.OrchSession = ""; return p }(), false},
		{"orkiestrator pracuje", func() Project { p := at(56 * time.Minute); p.Busy = "x"; return p }(), false},
		{"mały kontekst", func() Project { p := at(56 * time.Minute); p.OrchContextTokens = 20_000; return p }(), false},
		{"brak czasu", base, false},
	}
	for _, c := range cases {
		if got := cacheCompactDue(c.p, now); got != c.want {
			t.Errorf("%s: %v, oczekiwano %v", c.name, got, c.want)
		}
	}
}

func TestPreSleepDue(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	p := Project{OrchSession: "s", OrchContextTokens: 87_000, OrchLastAt: now.Add(-20 * time.Minute).Unix()}
	m := time.Minute
	cases := []struct {
		name        string
		p           Project
		idle, sleep time.Duration
		want        bool
	}{
		{"uśpienie za 3 min", p, 27 * m, 30 * m, true},
		{"uśpienie za 10 min", p, 20 * m, 30 * m, false},
		{"usypianie wyłączone", p, 50 * m, 0, false},
		{"bardzo krótki czas uśpienia", p, 3 * m, 3 * m, false},
		{"cache już wygasł", func() Project { q := p; q.OrchLastAt = now.Add(-2 * time.Hour).Unix(); return q }(), 27 * m, 30 * m, false},
		{"orkiestrator pracuje", func() Project { q := p; q.Busy = "x"; return q }(), 27 * m, 30 * m, false},
	}
	for _, c := range cases {
		if got := preSleepDue(c.p, now, c.idle, c.sleep); got != c.want {
			t.Errorf("%s: %v, oczekiwano %v", c.name, got, c.want)
		}
	}
}
