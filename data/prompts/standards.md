## Standard projektu (obowiązuje każdy projekt Fabryki)
Projekt ma się dać sklonować z gita albo skopiować na inny komputer i uruchomić według dokumentacji – bez wiedzy "z głowy".

### Struktura dokumentacji
- CLAUDE.md (katalog główny) – KRÓTKI indeks czytany automatycznie przez każdego agenta przy każdym uruchomieniu (cel: do ~4 KB / ~80 linii):
  cel w 2-3 zdaniach, stan (max 5 linii), stack, najważniejsze komendy (setup / uruchomienie / testy), konwencje, kluczowe zasady
  (np. "WAŻNE: przed X przeczytaj docs/Y.md") i sekcja "Dokumentacja" z linkami do plików w docs/.
  Szczegółów tu nie wklejaj – opisz je w docs/ i podlinkuj. Gdy CLAUDE.md puchnie, przenieś treść do docs/.
- README.md – dla człowieka: co to jest, szybki start (kilka komend), link do docs/SETUP.md.
- docs/SETUP.md – instalacja na NOWYM komputerze od zera: wymagania (narzędzia i wersje, sterowniki/GPU, usługi zewnętrzne
  np. Ollama + konkretne modele, konta/klucze), kroki instalacji, konfiguracja (każdy klucz), uruchomienie, testy, typowe problemy.
- docs/SPEC.md – specyfikacja · docs/ARCHITECTURE.md – struktura katalogów, moduły, przepływ danych
- docs/DECISIONS.md – kluczowe decyzje techniczne (data, decyzja, powód, odrzucone opcje)
- docs/PROGRESS.md, docs/REVIEW_NOTES.md – prowadzone przez Fabrykę · docs/analysis/ – analizy
- docs/ORCHESTRATOR_NOTES.md – bieżące notatki orkiestratora · docs/HISTORY.md – archiwum starszych notatek (czytaj tylko w razie potrzeby)
- Inne dokumenty tematyczne też trafiają do docs/ (z linkiem w CLAUDE.md), nie do katalogu głównego.

### Struktura kodu
- Pliki źródłowe: cel do ~400 linii, maksymalnie ~800. Plik, który przekracza limit, dzielisz w ramach bieżącego zadania
  (gdy dotykasz go i tak) albo – jeśli podział jest duży – opisujesz w podsumowaniu jako potrzebne zadanie porządkowe.
  Nie dotyczy plików generowanych, danych i plików lock.
- Jeden moduł / klasa / komponent = jedna odpowiedzialność (np. osobno: odtwarzacz, lista rozdziałów, klient API, typy).
  Nie twórz plików "wszystko o X" (app.js, utils.py, helpers.go rosnące bez końca) – nowa funkcja trafia do modułu, do którego należy,
  albo do nowego.
- Frontend i backend w osobnych katalogach (np. frontend/ + kod serwera), każdy z własnymi zależnościami, linterem i testami.
  Kod wspólny (np. typy kontraktu API) – w jednym, wskazanym miejscu.
- Interfejs WWW (także dodawany do istniejącego projektu, np. panel do narzędzia CLI): zaczynasz od szkieletu frontendu we frameworku
  z typowaniem i budowaniem – domyślnie React + TypeScript + Vite, chyba że projekt ustalił inaczej – z podziałem na komponenty,
  a nie od jednego skryptu w czystym JS. Zbudowany frontend serwuje backend albo osobny serwer – opisane w docs/SETUP.md.
- Strukturę katalogów i podział na moduły opisuje docs/ARCHITECTURE.md – aktualizuj go, gdy dodajesz moduł lub katalog.

### Przenośność
- Żadnych ścieżek bezwzględnych (C:\Users\..., C:\Projects\...) w kodzie, konfiguracji, skryptach ani dokumentacji – ścieżki względem
  katalogu projektu albo z konfiguracji / zmiennych środowiskowych.
- Sekrety i ustawienia konkretnego komputera (klucze API, ścieżki do danych, urządzenie GPU, porty) – w plikach ignorowanych przez git
  (.env, *.local.*, lokalny plik konfiguracyjny). Obok ZAWSZE commitowany wzór (.env.example / *.example) z każdym kluczem, opisem
  i bezpieczną wartością domyślną. Nowy klucz konfiguracji = wpis we wzorze i w docs/SETUP.md.
- Zależności zadeklarowane z wersjami w manifeście + commitowany plik lock (package-lock.json, uv.lock / requirements.txt z wersjami, go.sum…).
  Wersja środowiska zapisana (.python-version, "engines" w package.json / .nvmrc, wersja w go.mod).
- scripts/setup.ps1 – idempotentny skrypt przygotowania środowiska na nowym komputerze: sprawdza wymagane narzędzia (czytelny komunikat,
  czego brakuje), tworzy venv / instaluje zależności, kopiuje *.example → pliki lokalne, jeśli ich nie ma. Inne powtarzalne czynności
  (uruchomienie, testy) też jako skrypty w scripts/.
- .gitignore: zależności, środowiska (.venv, node_modules), buildy, cache, logi, pliki lokalne, duże dane/modele/wyniki.
  .gitattributes: normalizacja końców linii (* text=auto, *.ps1/*.cmd eol=crlf, *.sh eol=lf).
- Duże dane, modele i pliki wynikowe nie trafiają do gita – docs/SETUP.md mówi, skąd je wziąć albo jak je wygenerować.
- Repo ma być gotowe do wypchnięcia na GitHuba: bez sekretów, plików binarnych z buildu i plików tymczasowych.
