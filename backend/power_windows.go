//go:build windows

package main

import (
	"encoding/hex"
	"strings"
	"sync"
	"syscall"
	"time"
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

var (
	procGetLastInputInfo      = syscall.NewLazyDLL("user32.dll").NewProc("GetLastInputInfo")
	procGetTickCount          = syscall.NewLazyDLL("kernel32.dll").NewProc("GetTickCount")
	procGetSystemPowerStatus  = syscall.NewLazyDLL("kernel32.dll").NewProc("GetSystemPowerStatus")
	procLocalFree             = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
	procPowerGetActiveScheme  = syscall.NewLazyDLL("powrprof.dll").NewProc("PowerGetActiveScheme")
	procPowerReadACValueIndex = syscall.NewLazyDLL("powrprof.dll").NewProc("PowerReadACValueIndex")
	procPowerReadDCValueIndex = syscall.NewLazyDLL("powrprof.dll").NewProc("PowerReadDCValueIndex")
)

// userIdle – czas od ostatniego ruchu myszy / klawisza (ten sam licznik, od którego Windows liczy usypianie).
func userIdle() time.Duration {
	info := struct{ size, time uint32 }{size: 8}
	if r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&info))); r == 0 {
		return 0
	}
	now, _, _ := procGetTickCount.Call()
	return time.Duration(uint32(now)-info.time) * time.Millisecond
}

type winGUID struct {
	d1     uint32
	d2, d3 uint16
	d4     [8]byte
}

func parseGUID(s string) winGUID {
	b, _ := hex.DecodeString(strings.ReplaceAll(s, "-", ""))
	var g winGUID
	if len(b) != 16 {
		return g
	}
	g.d1 = uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
	g.d2 = uint16(b[4])<<8 | uint16(b[5])
	g.d3 = uint16(b[6])<<8 | uint16(b[7])
	copy(g.d4[:], b[8:])
	return g
}

var (
	subSleep    = parseGUID("238c9fa8-0aad-41ed-83f4-97be242c8f20")
	standbyIdle = parseGUID("29f6c1db-86da-48c5-9fdb-f2b67b1f44da")
	subVideo    = parseGUID("7516b95f-f776-4464-8c53-06167f40cc99")
	videoIdle   = parseGUID("3c0bc021-c8a8-4e07-a973-6b14cbcb2b7e")
)

// powerSetting – wartość ustawienia aktywnego planu zasilania dla bieżącego źródła (zasilacz / bateria).
func powerSetting(sub, setting *winGUID) (uint32, bool) {
	var status [12]byte // SYSTEM_POWER_STATUS; ACLineStatus: 0 = bateria
	ac := true
	if r, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&status[0]))); r != 0 && status[0] == 0 {
		ac = false
	}
	return powerSettingSource(ac, sub, setting)
}

// powerSettingSource – wartość ustawienia aktywnego planu zasilania dla zasilacza (ac) albo baterii.
func powerSettingSource(ac bool, sub, setting *winGUID) (uint32, bool) {
	var scheme *winGUID
	if r, _, _ := procPowerGetActiveScheme.Call(0, uintptr(unsafe.Pointer(&scheme))); r != 0 || scheme == nil {
		return 0, false
	}
	defer procLocalFree.Call(uintptr(unsafe.Pointer(scheme)))
	proc := procPowerReadACValueIndex
	if !ac {
		proc = procPowerReadDCValueIndex
	}
	var v uint32
	if r, _, _ := proc.Call(0, uintptr(unsafe.Pointer(scheme)), uintptr(unsafe.Pointer(sub)), uintptr(unsafe.Pointer(setting)), uintptr(unsafe.Pointer(&v))); r != 0 {
		return 0, false
	}
	return v, true
}

// sleepTimeout – po jakim czasie bez ruchu myszy/klawiatury Windows uśpi komputer (0 = nigdy / nieznane).
// Na Modern Standby uśpienie następuje już przy wygaszeniu ekranu, więc liczy się krótszy z obu czasów.
func sleepTimeout() time.Duration {
	best := uint32(0)
	pick := func(v uint32, ok bool) {
		if ok && v > 0 && (best == 0 || v < best) {
			best = v
		}
	}
	pick(powerSetting(&subSleep, &standbyIdle))
	if modernStandby() {
		pick(powerSetting(&subVideo, &videoIdle))
	}
	return time.Duration(best) * time.Second
}
