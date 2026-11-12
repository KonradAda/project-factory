package main

import "testing"

// TestModernStandbyDetect – wykrywanie nie może się wywracać; wynik zależy od maszyny (logowany).
func TestModernStandbyDetect(t *testing.T) {
	t.Logf("modern standby: %v", modernStandby())
}
