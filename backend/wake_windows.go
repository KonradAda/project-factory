//go:build windows

package main

import (
	"fmt"
	"syscall"
	"time"
	"unsafe"
)

var (
	procCreateWaitableTimerW   = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateWaitableTimerW")
	procSetWaitableTimer       = syscall.NewLazyDLL("kernel32.dll").NewProc("SetWaitableTimer")
	procCancelWaitableTimer    = syscall.NewLazyDLL("kernel32.dll").NewProc("CancelWaitableTimer")
	procWaitForMultipleObjects = syscall.NewLazyDLL("kernel32.dll").NewProc("WaitForMultipleObjects")
	procCreateEventW           = syscall.NewLazyDLL("kernel32.dll").NewProc("CreateEventW")
	procSetEvent               = syscall.NewLazyDLL("kernel32.dll").NewProc("SetEvent")
)

// "Zezwalaj na czasomierze wznawiania" w planie zasilania: 0 = wyłączone, 1 = włączone, 2 = tylko ważne (systemowe).
var rtcWake = parseGUID("bd3b718a-0680-4d9d-8ab2-e1d2b4ac806d")

func wakeSupported() bool { return true }

func wakeTimersAllowed() (ac, dc bool) {
	v, ok := powerSettingSource(true, &subSleep, &rtcWake)
	ac = ok && v == 1
	v, ok = powerSettingSource(false, &subSleep, &rtcWake)
	dc = ok && v == 1
	return
}

// armWakeTimer – systemowy budzik na godzinę at (fResume = wybudza komputer ze snu i hibernacji).
// onFire jest wołane po zadziałaniu; zwrócona funkcja anuluje budzik.
func armWakeTimer(at time.Time, onFire func()) (func(), error) {
	timer, _, err := procCreateWaitableTimerW.Call(0, 1, 0) // ręcznie resetowany, bez nazwy
	if timer == 0 {
		return nil, fmt.Errorf("CreateWaitableTimer: %v", err)
	}
	evt, _, err := procCreateEventW.Call(0, 1, 0, 0) // ręcznie resetowane, niezasygnalizowane
	if evt == 0 {
		syscall.CloseHandle(syscall.Handle(timer))
		return nil, fmt.Errorf("CreateEvent: %v", err)
	}
	cancelEvt := syscall.Handle(evt)
	// czas bezwzględny: jednostki 100 ns od 1601-01-01 UTC
	due := at.UnixNano()/100 + 116444736000000000
	if r, _, err := procSetWaitableTimer.Call(timer, uintptr(unsafe.Pointer(&due)), 0, 0, 0, 1); r == 0 {
		syscall.CloseHandle(syscall.Handle(timer))
		syscall.CloseHandle(cancelEvt)
		return nil, fmt.Errorf("SetWaitableTimer: %v", err)
	}
	go func() {
		handles := [2]syscall.Handle{syscall.Handle(timer), cancelEvt}
		r, _, _ := procWaitForMultipleObjects.Call(2, uintptr(unsafe.Pointer(&handles[0])), 0, uintptr(syscall.INFINITE))
		procCancelWaitableTimer.Call(timer)
		syscall.CloseHandle(syscall.Handle(timer))
		syscall.CloseHandle(cancelEvt)
		if r == 0 { // WAIT_OBJECT_0 – zadziałał budzik
			onFire()
		}
	}()
	return func() { procSetEvent.Call(uintptr(cancelEvt)) }, nil
}

// keepSystemUpBriefly – jednorazowo zeruje licznik bezczynności (bez ES_CONTINUOUS), żeby system wybudzony budzikiem
// nie zasnął, zanim Fabryka wznowi pracę i włączy właściwą blokadę usypiania.
func keepSystemUpBriefly() {
	_, _, _ = procSetThreadExecutionState.Call(esSystemRequired)
}
