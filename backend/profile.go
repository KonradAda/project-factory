package main

import (
	"fmt"
	"strings"
)

// ProjectProfile – opcjonalne ustalenia z formularza nowego projektu: rodzaj aplikacji i stack.
// Puste pola zostawiają decyzję wywiadowi orkiestratora.
type ProjectProfile struct {
	Kind     string `json:"kind"`     // "" | cli | api | web | frontend
	Frontend string `json:"frontend"` // np. "React + TypeScript + Vite"
	Backend  string `json:"backend"`  // np. "Python + FastAPI"
}

var projectKinds = map[string]string{
	"cli":      "narzędzie CLI / biblioteka (bez interfejsu graficznego)",
	"api":      "sam backend / API (bez interfejsu WWW)",
	"web":      "aplikacja z interfejsem WWW (frontend + backend)",
	"frontend": "sam frontend (strona/aplikacja w przeglądarce bez własnego backendu)",
}

// defaultFrontendStack – podpowiedź, gdy projekt ma interfejs, a użytkownik nie wskazał technologii.
const defaultFrontendStack = "React + TypeScript + Vite"

func (p ProjectProfile) normalized() ProjectProfile {
	p.Kind = strings.TrimSpace(p.Kind)
	if _, ok := projectKinds[p.Kind]; !ok {
		p.Kind = ""
	}
	p.Frontend = strings.TrimSpace(p.Frontend)
	p.Backend = strings.TrimSpace(p.Backend)
	return p
}

func (p ProjectProfile) empty() bool { return p.Kind == "" && p.Frontend == "" && p.Backend == "" }

func (p ProjectProfile) hasUI() bool { return p.Kind == "web" || p.Kind == "frontend" }

// stackLines – opis rodzaju i stacku (linie "- ..."); pusty, gdy użytkownik nic nie wybrał.
func (p ProjectProfile) stackLines() string {
	var sb strings.Builder
	if p.Kind != "" {
		fmt.Fprintf(&sb, "- Rodzaj: %s\n", projectKinds[p.Kind])
	}
	if p.Frontend != "" {
		fmt.Fprintf(&sb, "- Frontend: %s\n", p.Frontend)
	}
	if p.Backend != "" {
		fmt.Fprintf(&sb, "- Backend: %s\n", p.Backend)
	}
	return sb.String()
}

// kickoffNote – dopisek do pierwszej wiadomości orkiestratora: to już ustalone, nie pytaj o to ponownie.
func (p ProjectProfile) kickoffNote() string {
	if p.empty() {
		return ""
	}
	note := "\n\nUstalone przez użytkownika w formularzu (nie pytaj o to ponownie, najwyżej o szczegóły):\n" + p.stackLines()
	if p.hasUI() && p.Frontend == "" {
		note += fmt.Sprintf("- Frontend: nie wskazano – zaproponuj (domyślnie %s).\n", defaultFrontendStack)
	}
	if p.hasUI() {
		note += "Zaplanuj od początku osobny katalog frontend/ i podział kodu zgodny z sekcją \"Struktura kodu\" Standardu projektu.\n"
	}
	return note
}
