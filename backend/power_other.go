//go:build !windows

package main

import "time"

// setAwake – na innych systemach nic nie robi.
func setAwake(system, display bool) {}

func modernStandby() bool { return false }

// userIdle / sleepTimeout – poza Windows nieznane (kompakt przed uśpieniem nie działa, zostaje kompakt po 55 min).
func userIdle() time.Duration { return 0 }

func sleepTimeout() time.Duration { return 0 }

// Budzik po limicie – poza Windows niedostępny.
func wakeSupported() bool { return false }

func wakeTimersAllowed() (ac, dc bool) { return false, false }

func armWakeTimer(at time.Time, onFire func()) (func(), error) {
	return nil, errWakeUnsupported
}

func keepSystemUpBriefly() {}
