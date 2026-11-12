package main

import (
	"testing"
	"time"
)

func TestUsageBlock(t *testing.T) {
	a := NewApp(t.TempDir())
	if err := a.Load(); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour).Unix()
	cases := []struct {
		name    string
		util    float64
		resets  int64
		stop    float64
		blocked bool
	}{
		{"poniżej progu", 0.50, future, 90, false},
		{"na progu", 0.90, future, 90, true},
		{"powyżej progu", 0.97, future, 90, true},
		{"okno już odnowione", 0.97, time.Now().Add(-time.Minute).Unix(), 90, false},
		{"wyłączone (100)", 0.99, future, 100, false},
		{"niski próg", 0.31, future, 30, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			a.cfg.UsageStopPercent = c.stop
			a.updateUsage(map[string]UsageWindow{"five_hour": {Utilization: c.util, ResetsAt: c.resets}})
			got, _, _ := a.usageBlock()
			if got != c.blocked {
				t.Fatalf("usageBlock()=%v, oczekiwano %v", got, c.blocked)
			}
		})
	}
}
