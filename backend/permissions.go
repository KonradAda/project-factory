package main

// Tryb uprawnień agentów (Ustawienia → Bezpieczeństwo).
//   - "full" (domyślny, jak dotąd): --dangerously-skip-permissions – agent wykonuje każde polecenie bez sprawdzania.
//   - "auto": --permission-mode auto – klasyfikator Claude CLI przepuszcza zwykłą pracę w projekcie, a blokuje ryzykowne
//     polecenia (usuwanie poza projektem, wysyłanie danych na zewnątrz, git push, zmiany w systemie). W trybie -p nikt nie
//     odpowiada na pytania o zgodę, więc zablokowane polecenie jest po prostu odrzucane – reguła permissionRuleAuto każe
//     wtedy agentowi zatrzymać zadanie z pytaniem do użytkownika zamiast obchodzić blokadę.

const (
	permissionFull = "full"
	permissionAuto = "auto"
)

func normalizePermissionMode(m string) string {
	if m == permissionAuto {
		return permissionAuto
	}
	return permissionFull
}

// permissionArgs – flagi Claude CLI dla wybranego trybu.
func permissionArgs(mode string) []string {
	if normalizePermissionMode(mode) == permissionAuto {
		return []string{"--permission-mode", "auto"}
	}
	return []string{"--dangerously-skip-permissions"}
}

// permissionRuleAuto – dopisywana do promptu systemowego każdej roli tylko w trybie "auto".
const permissionRuleAuto = `## Uprawnienia (tryb auto)
- Polecenia ocenia system uprawnień; ryzykowne (np. usuwanie poza katalogiem projektu, wysyłanie danych na zewnątrz, zmiany w systemie)
  są odrzucane. Jeśli Twoje polecenie zostanie odrzucone, NIE obchodź blokady innym poleceniem ani narzędziem i nie okrajaj po cichu zadania.
  Zakończ zadanie ze statusem "blocked" i w pytaniu opisz: co chciałeś zrobić (dokładne polecenie), po co, i jaką widzisz alternatywę.
  Jeśli nie wykonujesz zadania (rozmowa z użytkownikiem), napisz mu to wprost w odpowiedzi.`
