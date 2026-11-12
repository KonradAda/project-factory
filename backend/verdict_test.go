package main

import (
	"strings"
	"testing"
)

func TestVerdictNormalize(t *testing.T) {
	cases := []struct {
		name       string
		v          verdict
		wantStatus string
		wantMinor  int
	}{
		{"pass bez uwag", verdict{Status: "pass"}, "pass", 0},
		{"pass z minor", verdict{Status: "pass", Findings: []finding{{Severity: "minor", Problem: "nazwa"}}}, "pass", 1},
		{"pass z major → fail", verdict{Status: "pass", Findings: []finding{{Severity: "major", Problem: "połknięty błąd"}, {Severity: "minor", Problem: "x"}}}, "fail", 1},
		{"fail z blocker", verdict{Status: "fail", Findings: []finding{{Severity: "blocker", Problem: "SQL injection"}}}, "fail", 0},
		{"blocked zostaje", verdict{Status: "blocked", Findings: []finding{{Severity: "minor", Problem: "x"}}}, "blocked", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := c.v
			minor := v.normalize()
			if v.Status != c.wantStatus || len(minor) != c.wantMinor {
				t.Fatalf("status=%s minor=%d, oczekiwano %s/%d", v.Status, len(minor), c.wantStatus, c.wantMinor)
			}
			if v.Status == "fail" && len(c.v.Findings) > 0 && !strings.Contains(v.Feedback, "Do poprawy") {
				t.Fatalf("feedback bez listy poprawek: %q", v.Feedback)
			}
		})
	}
}
