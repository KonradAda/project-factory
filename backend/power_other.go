//go:build !windows

package main

import "time"

// setAwake – na innych systemach nic nie robi.
func setAwake(system, display bool) {}

func modernStandby() bool { return false }

// userIdle / sleepTimeout – poza Windows nieznane (kompakt przed uśpieniem nie działa, zostaje kompakt po 55 min).
func userIdle() time.Duration { return 0 }

func sleepTimeout() time.Duration { return 0 }
