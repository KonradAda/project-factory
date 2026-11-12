//go:build !windows

package main

// setAwake – na innych systemach nic nie robi.
func setAwake(system, display bool) {}

func modernStandby() bool { return false }
