# Fabryka Projektów

Lokalny dashboard, w którym agenci Claude (przez **Claude Code CLI**, nie API) budują aplikację:
orkiestrator prowadzi z Tobą wywiad, pisze specyfikację, rozkłada pracę na zadania, a agenci
(analityk, developer, code reviewer, tester) realizują je po kolei.

## Uruchomienie

```powershell
./start.ps1            # buduje frontend + backend i otwiera http://127.0.0.1:47810
```

Wymagania: Go 1.22+, Node 18+, zalogowany `claude` CLI, git.

Tryb deweloperski UI: `cd backend; go run . -root ..` oraz `cd frontend; npm run dev` (http://localhost:47811).

## Przenoszenie na inny komputer

1. Na starym komputerze: `./pack.ps1` → powstaje `..\projects_factory-<data>.zip` (bez node_modules, .venv, cache
   i zbudowanych plików; z kopią historii rozmów orkiestratora).
2. Na nowym: rozpakuj w dowolnym miejscu, zaloguj `claude` CLI i uruchom `start.cmd`.

Przy starcie Fabryka sama:
- odtwarza historię rozmowy orkiestratora z `data/projects/<id>/sessions/` tam, gdzie szuka jej Claude CLI
  (`~/.claude/projects/...`). Gdy kopii nie ma, startuje nową sesję z kontekstem z `CLAUDE.md`, SPEC i czatu,
- poprawia ścieżki i linki git worktree zadań równoległych (`git worktree repair`), gdy katalog zmienił położenie.

Ustawienia konkretnego komputera trzymaj w `factory.local.env` (wzór: `factory.local.env.example`, nie jest pakowany):
`FACTORY_ADDR` (adres/port), `FACTORY_CLAUDE_PATH` (ścieżka do `claude`), `CLAUDE_CONFIG_DIR`.

Środowiska budowanych aplikacji (np. `.venv` Pythona, `node_modules`) trzeba na nowym komputerze odtworzyć –
agenci zrobią to przy kolejnym zadaniu.

## Standard projektu

Każdy projekt budowany przez Fabrykę ma dać się sklonować z gita albo skopiować na inny komputer i uruchomić według dokumentacji.
Zasady są w `data/prompts/standards.md` (Ustawienia → 📐 Standard projektu) i trafiają do promptu każdej roli:

```
<projekt>/
├── CLAUDE.md            krótki indeks dla agentów: cel, stack, komendy, konwencje, linki do docs/
├── README.md            dla człowieka: co to jest + szybki start
├── .env.example, *.example   wzory ustawień komputera (prawdziwe pliki są w .gitignore)
├── scripts/setup.ps1    przygotowanie środowiska na nowym komputerze
└── docs/
    ├── SETUP.md         instalacja od zera: wymagania, konfiguracja, uruchomienie, testy
    ├── SPEC.md, ARCHITECTURE.md, DECISIONS.md
    ├── PROGRESS.md, REVIEW_NOTES.md, ORCHESTRATOR_NOTES.md
    └── analysis/
```

Pilnowanie: plan zaczyna się od zadania „setup” z tymi elementami, code reviewer traktuje naruszenia przenośności jako uwagi
`major`, a po ukończeniu wszystkich zadań Fabryka raz dodaje zadanie **Weryfikacja przenośności (czysty klon)**.

## Przebieg

1. **Nowy projekt** – nazwa + swobodny opis pomysłu.
2. **Wywiad** (zakładka Czat) – orkiestrator zadaje pytania partiami, z proponowanymi odpowiedziami.
   Gdy uzna, że wie dość, podświetli przycisk **Generuj specyfikację i plan**.
3. **Plan** – powstaje `docs/SPEC.md`, indeks `CLAUDE.md`, pozostałe dokumenty w `docs/` i zadania na tablicy.
   Na górze lista rzeczy potrzebnych od Ciebie (jeśli są). Możesz edytować zadania lub poprosić o zmiany w czacie.
4. **Zatwierdź i uruchom** – silnik bierze zadania po kolei (z uwzględnieniem zależności):
   `developer → code reviewer → tester`. Odrzucenie wraca do developera z uwagami.
   Po N nieudanych próbach decyzję podejmuje orkiestrator (nowe podejście / pytanie do Ciebie / pominięcie).
   Ukończone zadanie = lokalny commit git + wpis w `docs/PROGRESS.md`.
   **Równoległość** – w nagłówku projektu „🤖 agenci: − N +” (1–6, domyślnie 1). Przy 1 zadania idą po kolei
   w katalogu projektu. Przy N > 1 każde nowe zadanie dostaje osobny git worktree
   (`workspaces/.worktrees/<projekt>/task-N`, gałąź `factory/task-N`), po każdym etapie jest commit na tej gałęzi,
   a po przejściu wszystkich etapów gałąź jest scalana do głównej i worktree usuwany. Konflikt scalania
   wraca zadanie do developera (konflikty rozwiązuje w swoim worktree), potem znów review i testy.
   Worktree zadań anulowanych/usuniętych/zresetowanych jest sprzątany automatycznie.
5. **Pytania** – zadanie, które wymaga Twojej decyzji, trafia do kolumny *Zablokowane*, a pytanie pojawia się w czacie.
   Odpowiedz w karcie zadania albo w czacie.
6. **Limity** – po osiągnięciu limitu użycia praca staje i wznawia się automatycznie po odnowieniu.
7. **Kontynuacja** – stan jest zapisany na dysku. Po restarcie kliknij **Kontynuuj** albo napisz w czacie „jedziemy dalej”.

## Gdzie co jest

| Ścieżka | Zawartość |
|---|---|
| `workspaces/<projekt>/` | kod budowanej aplikacji (osobne lokalne repo git) |
| `workspaces/<projekt>/CLAUDE.md` | **indeks projektu** – czytany automatycznie przez każdego agenta |
| `workspaces/<projekt>/docs/` | SETUP, SPEC, ARCHITECTURE, DECISIONS, PROGRESS, notatki orkiestratora, analizy |
| `data/projects/<id>/state.json` | stan: czat, zadania, uruchomienia |
| `data/projects/<id>/runs/*.jsonl` | logi sesji agentów |
| `data/prompts/<rola>.md` | prompty systemowe ról (edytowalne w Ustawieniach) |
| `data/prompts/standards.md` | Standard projektu – dołączany do promptu każdej roli |
| `data/config.json` | modele per rola, liczba prób, włączanie review/testów |

## Uwaga o uprawnieniach

Agenci działają z `--dangerously-skip-permissions` (pełna autonomia), w katalogu projektu i z instrukcją,
by nie wychodzić poza niego ani nie robić `git push`. To ograniczenie przez prompt, nie sandbox.
