package main

import (
	"fmt"
	"strings"
)

// Wznawianie sesji agentów przy kolejnych próbach zadania.
// Odrzucenie przez review/testy wracało dotąd do developera ŚWIEŻĄ sesją – agent od nowa czytał CLAUDE.md, docs i kod,
// a recenzent od nowa czytał cały diff. Wznowiona sesja ma ten kontekst w cache (dużo tańszy niż ponowne czytanie),
// a polecenie zawiera tylko nowe wpisy historii zadania.

// resumeContextLimit – powyżej tego rozmiaru kontekstu sesja nie jest wznawiana (świeży start jest wtedy tańszy i czystszy).
const resumeContextLimit = 100_000

const verdictInstruction = "\nNa koniec zwróć werdykt (structured output): status pass|fail|blocked, summary (2-5 zdań po polsku), feedback (dla fail – konkretne poprawki), question (dla blocked – pytanie do użytkownika), findings (lista uwag: severity blocker|major|minor, file, problem, fix – blocker/major oznacza odrzucenie, minor trafia do długu technicznego)), lesson (tylko recenzent/tester przy odrzuceniu, opcjonalnie: jedna ogólna zasada dla developerów, jeśli ten typ błędu może się powtórzyć w innych zadaniach – bez nazw plików, np. „Walidacja regexem: fullmatch zamiast $, bo $ pasuje też przed końcowym \\n”; pomiń, gdy błąd jest jednorazowy)."

func resumableRole(role string) bool { return role == "developer" || role == "reviewer" }

func canResumeStage(role string, t *Task, prev StageSession) bool {
	return resumableRole(role) && prev.ID != "" && len(t.Conflicts) == 0 &&
		prev.Context > 0 && prev.Context < resumeContextLimit && prev.Comments <= len(t.Comments)
}

// followupPrompt – polecenie dla wznowionej sesji: tylko wpisy historii dodane od jej poprzedniego uruchomienia.
func followupPrompt(t *Task, role string, since int) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Zadanie #%d: %s – kolejna runda (próba nr %d)\n", t.ID, t.Title, t.Attempts+1)
	sb.WriteString("Kontynuujesz to zadanie w tej samej sesji – opis, kryteria akceptacji i kod już znasz. " +
		"Od Twojego poprzedniego etapu inni mogli zmienić pliki – opieraj się na aktualnym stanie (git status / git diff), nie na pamięci.\n\n")
	var news []Comment
	for _, c := range t.Comments[since:] {
		if c.Author == role {
			continue // własny werdykt z poprzedniej rundy agent już zna
		}
		// recenzent nie widzi samooceny developera (jak w stagePrompt)
		if role == "reviewer" && strings.HasPrefix(c.Text, "✅") {
			continue
		}
		news = append(news, c)
	}
	if len(news) > 0 {
		sb.WriteString("## Nowe wpisy w historii zadania\n")
		for _, c := range news {
			fmt.Fprintf(&sb, "### [%s]\n%s\n\n", c.Author, trunc(c.Text, 3000))
		}
	}
	sb.WriteString("## Polecenie\n")
	switch role {
	case "developer":
		sb.WriteString("Popraw implementację zgodnie z nowymi uwagami (WSZYSTKIE blocker/major), zbuduj projekt i uruchom testy.\n")
	case "reviewer":
		sb.WriteString("Developer wprowadził poprawki po Twoim poprzednim review. Zrób ponowne review (git status / git diff / nowe pliki; " +
			"w osobnym worktree także `git diff <główna>...HEAD`): sprawdź, czy KAŻDA Twoja poprzednia uwaga blocker/major jest poprawnie naprawiona, " +
			"i krytycznie oceń kod zmieniony w poprawce. Uwagi minor z poprzedniej rundy już zapisano – nie powtarzaj ich. Nie zmieniaj kodu.\n")
	}
	sb.WriteString(verdictInstruction)
	return sb.String()
}
