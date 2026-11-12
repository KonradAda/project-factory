//go:build windows

package main

import (
	"sync"
	"syscall"
	"unsafe"
)

var (
	procSetThreadExecutionState = syscall.NewLazyDLL("kernel32.dll").NewProc("SetThreadExecutionState")
	procCallNtPowerInformation  = syscall.NewLazyDLL("powrprof.dll").NewProc("CallNtPowerInformation")
)

const (
	esContinuous      = 0x80000000
	esSystemRequired  = 0x00000001
	esDisplayRequired = 0x00000002

	systemPowerCapabilities = 4  // POWER_INFORMATION_LEVEL
	aoacOffset              = 20 // SYSTEM_POWER_CAPABILITIES.AoAc (po 15 BOOLEAN-ach, 2 BYTE-ach i 3 BOOLEAN-ach)
)

// setAwake – blokuje (albo zwalnia) usypianie systemu / wygaszanie ekranu.
// Stan dotyczy wątku systemowego, więc wywołujący musi trzymać runtime.LockOSThread.
func setAwake(system, display bool) {
	flags := uintptr(esContinuous)
	if system {
		flags |= esSystemRequired
	}
	if display {
		flags |= esDisplayRequired
	}
	_, _, _ = procSetThreadExecutionState.Call(flags)
}

var (
	modernStandbyOnce sync.Once
	modernStandbyVal  bool
)

// modernStandby – czy komputer używa Modern Standby (S0 Low Power Idle). Na takich komputerach Windows
// wchodzi w stan wstrzymania razem z wygaszeniem ekranu i samo "system required" go nie powstrzymuje.
func modernStandby() bool {
	modernStandbyOnce.Do(func() {
		var buf [256]byte
		r, _, _ := procCallNtPowerInformation.Call(systemPowerCapabilities, 0, 0,
			uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		modernStandbyVal = r == 0 && buf[aoacOffset] != 0
	})
	return modernStandbyVal
}
