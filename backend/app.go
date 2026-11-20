package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

type RoleConfig struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
	Tools  string `json:"tools"`
}

const (
	toolsFull     = "Task,Bash,PowerShell,Read,Write,Edit,Glob,Grep,WebSearch,TaskStop"
	toolsReadOnly = "Task,Bash,PowerShell,Read,Glob,Grep,WebSearch"
)

type Config struct {
	ClaudePath  string `json:"claudePath"`
	MaxAttempts int    `json:"maxAttempts"`
	// po przekroczeniu tego rozmiaru kontekstu orkiestrator zapisuje notatki i startuje nową sesję
	OrchContextLimit int `json:"orchContextLimit"`
	// próg zużycia limitu 5h (w %), po którym realizacja projektów się zatrzymuje do odnowienia; 0/100 = wyłączone
	UsageStopPercent float64               `json:"usageStopPercent"`
	ReviewerEnabled  bool                  `json:"reviewerEnabled"`
	TesterEnabled    bool                  `json:"testerEnabled"`
	Roles            map[string]RoleConfig `json:"roles"`
	// powiadomienia (dźwięk + okienko systemowe) przy przekroczeniu progów limitu 5h – obsługuje je przeglądarka
	UsageAlerts []UsageAlert `json:"usageAlerts"`
	// zasilanie: nie usypiaj komputera (i opcjonalnie nie wygaszaj ekranu), dopóki agenci pracują
	KeepAwake     bool `json:"keepAwake"`
	KeepDisplayOn bool `json:"keepDisplayOn"`
	// auto-kompakt: 5 min przed wygaśnięciem cache dużej sesji orkiestratora zapisz notatki i zamknij sesję (cache_compact.go)
	AutoCompactCache bool `json:"autoCompactCache"`
	// tryb uprawnień agentów: "full" (bez sprawdzania) | "auto" (klasyfikator blokuje ryzykowne polecenia) – permissions.go
	PermissionMode string `json:"permissionMode"`
	// budzik: przy czekaniu na limit wybudź komputer (sen / hibernacja) chwilę po odnowieniu – wake.go
	WakeAfterLimit bool `json:"wakeAfterLimit"`
	// wysyłanie wiadomości w czacie: "enter" (Enter wysyła, Shift+Enter = nowa linia) | "" / "ctrl" (Ctrl+Enter wysyła)
	ChatSendKey string `json:"chatSendKey"`
}

type UsageAlert struct {
	Percent float64 `json:"percent"`
	Sound   string  `json:"sound"` // chime | gong | alarm | none
}

func defaultConfig() Config {
	return Config{
		ClaudePath: "claude", MaxAttempts: 3, ReviewerEnabled: true, TesterEnabled: true, OrchContextLimit: 120000, UsageStopPercent: 90,
		KeepAwake: true,
		Roles: map[string]RoleConfig{
			"orchestrator": {Model: "opus", Tools: toolsFull},
			"analyst":      {Model: "sonnet", Tools: toolsFull},
			"developer":    {Model: "sonnet", Tools: toolsFull},
			"reviewer":     {Model: "sonnet", Tools: toolsReadOnly},
			"tester":       {Model: "sonnet", Tools: toolsFull},
		},
		UsageAlerts: []UsageAlert{{50, "chime"}, {75, "gong"}, {90, "alarm"}},
	}
}

type App struct {
	root, dataDir, wsDir, promptsDir string

	cfgMu sync.Mutex
	cfg   Config

	storesMu sync.Mutex
	stores   map[string]*ProjectStore

	orchMu sync.Map // projectID -> *sync.Mutex

	hub    *Hub
	engine *Engine
	usage  usageTracker
	wake   *wakeScheduler // budzik po limicie (wake.go)

	skipWarned sync.Map // projectID -> ostatnio zgłoszony zestaw pominiętych ścieżek (gitsafety.go)
}

func NewApp(root string) *App {
	a := &App{
		root:       root,
		dataDir:    filepath.Join(root, "data"),
		wsDir:      filepath.Join(root, "workspaces"),
		promptsDir: filepath.Join(root, "data", "prompts"),
		stores:     map[string]*ProjectStore{},
		hub:        NewHub(),
		wake:       newWakeScheduler(),
	}
	a.engine = NewEngine(a)
	return a
}

func (a *App) Load() error {
	for _, d := range []string{a.dataDir, a.wsDir, a.promptsDir, filepath.Join(a.dataDir, "projects")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			return err
		}
	}
	// konfiguracja
	a.cfg = defaultConfig()
	cfgPath := filepath.Join(a.dataDir, "config.json")
	if b, err := os.ReadFile(cfgPath); err == nil {
		_ = json.Unmarshal(b, &a.cfg)
	}
	for r, rc := range defaultConfig().Roles {
		cur, ok := a.cfg.Roles[r]
		if !ok {
			cur = rc
		}
		if cur.Tools == "" {
			cur.Tools = rc.Tools
		}
		a.cfg.Roles[r] = cur
	}
	if a.cfg.UsageStopPercent == 0 {
		a.cfg.UsageStopPercent = 90
	}
	a.loadUsage()
	if a.cfg.OrchContextLimit <= 0 {
		a.cfg.OrchContextLimit = 120000
	}
	_ = a.saveConfig()
	// prompty
	for _, r := range roleNames {
		p := a.promptPath(r)
		if _, err := os.Stat(p); os.IsNotExist(err) {
			_ = os.WriteFile(p, []byte(defaultPrompts[r]), 0o644)
		}
	}
	a.ensureStandards()
	// projekty
	entries, _ := os.ReadDir(filepath.Join(a.dataDir, "projects"))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(a.dataDir, "projects", e.Name(), "state.json")
		st, err := loadState(path)
		if err != nil {
			fmt.Println("skipping project", e.Name(), err)
			continue
		}
		s := &ProjectStore{st: st, path: path, app: a}
		a.stores[st.Project.ID] = s
		// sprzątanie po restarcie
		s.Update(func(st *State) {
			st.Project.Busy, st.Project.ActiveRun, st.Project.Workers = "", "", nil
			// zadania rozpoczęte przed wprowadzeniem trybów pracują dalej w katalogu projektu
			for _, t := range st.Tasks {
				if t.Mode == "" && len(t.Runs) > 0 && t.Status != "done" && t.Status != "cancelled" {
					t.Mode = modeInPlace
				}
			}
			for _, r := range st.Runs {
				if r.Status == "running" {
					r.Status = "interrupted"
					if t := st.Task(r.TaskID); t != nil && r.Kind == "task" {
						t.Comments = append(t.Comments, Comment{Author: "system", Text: interruptedNote(r.Role), Time: time.Now()})
						t.Status, t.Paused = activeStatus(r.Role), true
					}
				}
			}
			for _, t := range st.Tasks {
				if !t.Paused && (t.Status == "in_progress" || t.Status == "review" || t.Status == "testing") {
					t.Status = idleStatus(t)
				}
			}
			st.Project.AppRunning = false // procesy z poprzedniego uruchomienia Fabryki nie są śledzone
			st.Project.Busy = ""          // po restarcie nic nie pracuje (m.in. napis "czekam na limit" zostawał na zawsze)
			if st.Project.OrchSession != "" && st.Project.OrchLastAt == 0 { // sesje sprzed licznika cache – czas z ostatniego runu
				for _, r := range st.Runs {
					if r.Role == "orchestrator" && r.SessionID == st.Project.OrchSession && r.EndedAt != nil && r.EndedAt.Unix() > st.Project.OrchLastAt {
						st.Project.OrchLastAt = r.EndedAt.Unix()
					}
				}
			}
			switch st.Project.Phase {
			case "running":
				st.Project.Phase = "paused"
				st.Project.PauseReason = "Serwer Fabryki został zrestartowany. Kliknij „Kontynuuj” albo napisz w czacie „jedziemy dalej”."
			case "planning":
				st.Project.Phase = "interview"
			}
		})
		a.repairWorktrees(s)
		rotateReviewNotes(a.workspace(s.Snapshot())) // za duże REVIEW_NOTES.md → starsze wpisy do docs/archive/
		if sid := s.Snapshot().Project.OrchSession; sid != "" {
			a.backupSession(st.Project.ID, a.workspace(s.Snapshot()), sid)
		}
		a.recoverJobs(st.Project.ID)
	}
	return nil
}

func (a *App) saveConfig() error {
	b, _ := json.MarshalIndent(a.cfg, "", "  ")
	return os.WriteFile(filepath.Join(a.dataDir, "config.json"), b, 0o644)
}

func (a *App) roleCfg(role string) RoleConfig {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.cfg.Roles[role]
}

func (a *App) config() Config {
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	return a.cfg
}

func (a *App) promptPath(role string) string { return filepath.Join(a.promptsDir, role+".md") }

func (a *App) store(id string) *ProjectStore {
	a.storesMu.Lock()
	defer a.storesMu.Unlock()
	return a.stores[id]
}

func (a *App) allStores() []*ProjectStore {
	a.storesMu.Lock()
	defer a.storesMu.Unlock()
	out := make([]*ProjectStore, 0, len(a.stores))
	for _, s := range a.stores {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Snapshot().Project.CreatedAt.After(out[j].Snapshot().Project.CreatedAt)
	})
	return out
}

func (a *App) orchLock(pid string) *sync.Mutex {
	m, _ := a.orchMu.LoadOrStore(pid, &sync.Mutex{})
	return m.(*sync.Mutex)
}

func (a *App) workspace(st State) string {
	if filepath.IsAbs(st.Project.Workspace) {
		return st.Project.Workspace
	}
	return filepath.Join(a.wsDir, st.Project.Workspace)
}

// wsKey – nazwa katalogu projektu w workspaces/.worktrees (projekt zewnętrzny: od ID, nie od ścieżki).
func wsKey(st State) string {
	if filepath.IsAbs(st.Project.Workspace) {
		return "ext-" + st.Project.ID
	}
	return st.Project.Workspace
}

func (a *App) runLogPath(pid, runID string) string {
	return filepath.Join(a.dataDir, "projects", pid, "runs", runID+".jsonl")
}

// logger zapisuje zdarzenia sesji do pliku i publikuje je na żywo.
func (a *App) logger(pid, runID string) func(LogEvent) {
	path := a.runLogPath(pid, runID)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	var mu sync.Mutex
	return func(ev LogEvent) {
		mu.Lock()
		if f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			b, _ := json.Marshal(ev)
			_, _ = f.Write(append(b, '\n'))
			_ = f.Close()
		}
		mu.Unlock()
		a.hub.Pub("log", map[string]any{"projectId": pid, "runId": runID, "event": ev})
	}
}

// ---- Tworzenie projektu ----

var slugRe = regexp.MustCompile(`[^a-z0-9]+`)

func slugify(s string) string {
	repl := strings.NewReplacer("ą", "a", "ć", "c", "ę", "e", "ł", "l", "ń", "n", "ó", "o", "ś", "s", "ź", "z", "ż", "z")
	s = slugRe.ReplaceAllString(repl.Replace(strings.ToLower(s)), "-")
	s = strings.Trim(s, "-")
	if s == "" {
		s = "projekt"
	}
	return trunc(s, 40)
}

func (a *App) CreateProject(name, idea string, prof ProjectProfile) (*ProjectStore, error) {
	prof = prof.normalized()
	slug := slugify(name)
	ws := slug
	for i := 2; ; i++ {
		if _, err := os.Stat(filepath.Join(a.wsDir, ws)); os.IsNotExist(err) {
			break
		}
		ws = fmt.Sprintf("%s-%d", slug, i)
	}
	dir := filepath.Join(a.wsDir, ws)
	if err := os.MkdirAll(filepath.Join(dir, "docs"), 0o755); err != nil {
		return nil, err
	}
	memory := projectMemoryTemplate(name, idea, prof)
	_ = os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(memory), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "docs", "PROGRESS.md"), []byte("# Postęp\n\n"), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "docs", "SETUP.md"), []byte(setupTemplate), 0o644)
	_ = os.WriteFile(filepath.Join(dir, "docs", "DECISIONS.md"), []byte(decisionsTemplate), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(defaultGitignore), 0o644)
	_ = os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte(defaultGitattributes), 0o644)
	gitRun(dir, "init")
	gitCommit(dir, "Inicjalizacja projektu")

	id := newID()
	st := &State{Project: Project{
		ID: id, Name: name, Idea: idea, Phase: "interview", Workspace: ws,
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}}
	s := &ProjectStore{st: st, path: filepath.Join(a.dataDir, "projects", id, "state.json"), app: a}
	a.storesMu.Lock()
	a.stores[id] = s
	a.storesMu.Unlock()
	shown := idea
	if !prof.empty() {
		shown += "\n\n" + prof.stackLines()
	}
	s.Update(func(st *State) { st.AddMessage("user", shown, 0, "") })

	go a.OrchestratorTurn(id, "chat", fmt.Sprintf("Nowy projekt: %q.\nPomysł użytkownika:\n%s%s\n\nRozpocznij wywiad.", name, idea, prof.kickoffNote()))
	return s, nil
}

func gitRun(dir string, args ...string) (string, error) {
	full := append([]string{"-c", "user.name=Projects Factory", "-c", "user.email=factory@localhost", "-c", "core.autocrlf=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// ---- Orkiestrator ----

func boardContext(st State) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "[KONTEKST FABRYKI]\nFaza projektu: %s\n", st.Project.Phase)
	if st.Project.Source != "" {
		fmt.Fprintf(&sb, "Projekt ZAIMPORTOWANY (istniejący kod z: %s) – rozwijaj istniejący kod zgodnie z jego stackiem i konwencjami, nie przepisuj od zera; "+
			"zadanie setup tylko uzupełnia braki względem Standardu projektu.\n", st.Project.Source)
	}
	if len(st.Tasks) == 0 {
		sb.WriteString("Zadania: brak\n")
	} else {
		// Blok idzie z KAŻDĄ wiadomością i zostaje w historii sesji – pełna lista zakończonych zadań
		// (dziesiątki pozycji) zjadała ~2k tokenów na wiadomość. Starsze zakończone zwijamy do samych numerów.
		var done []int
		for _, t := range st.Tasks {
			if t.Status == "done" && !t.Held {
				done = append(done, t.ID)
			}
		}
		hidden := map[int]bool{}
		if len(done) > recentDoneInContext {
			old := done[:len(done)-recentDoneInContext]
			for _, id := range old {
				hidden[id] = true
			}
			fmt.Fprintf(&sb, "Zakończone wcześniej (%d): %s – szczegóły w git log i docs/, nie w tym bloku.\n", len(old), idRanges(old))
		}
		sb.WriteString("Zadania:\n")
		for _, t := range st.Tasks {
			if hidden[t.ID] {
				continue
			}
			fmt.Fprintf(&sb, "- #%d [%s] (%s) %s", t.ID, t.Status, t.Role, t.Title)
			if t.Held {
				sb.WriteString(" (ODŁOŻONE przez użytkownika – nie realizować, dopóki go nie przywróci)")
			}
			if isOpen(t) && t.NotBefore > 0 {
				fmt.Fprintf(&sb, " (TERMIN: nie wcześniej niż %s – Fabryka uruchomi je sama)", fmtNotBefore(t.NotBefore))
			}
			if len(t.DependsOn) > 0 {
				fmt.Fprintf(&sb, " (zależy od %v)", t.DependsOn)
			}
			if t.Status == "blocked" && t.Question != "" {
				fmt.Fprintf(&sb, "\n    PYTANIE: %s", t.Question)
			}
			sb.WriteString("\n")
		}
	}
	sb.WriteString(jobsContext(st))
	sb.WriteString("[/KONTEKST FABRYKI]\n\n")
	return sb.String()
}

// recentDoneInContext – ile ostatnich zakończonych zadań pokazujemy w bloku kontekstu z pełnym tytułem.
const recentDoneInContext = 5

// idRanges skraca listę numerów do zakresów: [1 2 3 5 7 8] → "#1–#3, #5, #7–#8".
func idRanges(ids []int) string {
	var parts []string
	for i := 0; i < len(ids); {
		j := i
		for j+1 < len(ids) && ids[j+1] == ids[j]+1 {
			j++
		}
		if j == i {
			parts = append(parts, fmt.Sprintf("#%d", ids[i]))
		} else {
			parts = append(parts, fmt.Sprintf("#%d–#%d", ids[i], ids[j]))
		}
		i = j + 1
	}
	return strings.Join(parts, ", ")
}

// orchestratorCall uruchamia orkiestratora w jego sesji (trzeba trzymać orchLock).
// Gdy kontekst sesji urósł ponad limit, najpierw zapisuje notatki i startuje nową sesję.
func (a *App) orchestratorCall(pid, kind, prompt, schema string, taskID int) (*ClaudeResult, string, error) {
	st := a.store(pid).Snapshot()
	if limit := a.config().OrchContextLimit; st.Project.OrchSession != "" && limit > 0 && st.Project.OrchContextTokens > limit {
		a.rotateOrchestrator(pid, true, fmt.Sprintf("kontekst przekroczył %dk tokenów", limit/1000))
	}
	return a.orchestratorRun(pid, kind, prompt, schema, taskID)
}

const handoffInstruction = `Ta sesja zaraz zostanie zamknięta, a rozmowę przejmie nowa sesja orkiestratora BEZ tej historii (oszczędzanie kontekstu).
Najpierw przenieś trwałe ustalenia z tej rozmowy do właściwych dokumentów (docs/SPEC.md, docs/DECISIONS.md, docs/SETUP.md itd.).
Potem napisz od nowa docs/ORCHESTRATOR_NOTES.md (poprzednie notatki Fabryka już zarchiwizowała w docs/HISTORY.md):
przenieś z poprzednich notatek to, co nadal obowiązuje, dodaj nowe, pomiń nieaktualne. Jeśli w CLAUDE.md jest stara sekcja
"## Notatki orkiestratora" – przenieś ją tutaj i usuń z CLAUDE.md.
Treść: kluczowe ustalenia z użytkownikiem, decyzje i ich powody, odrzucone opcje, otwarte pytania, na czym skończyliśmy,
ważne ścieżki/źródła/linki. Zwięźle (do ~60 linii) – nowa sesja dostanie te notatki na starcie.
Na koniec zaktualizuj sekcję "## Stan" w CLAUDE.md: max 5 linii (etap, co działa, co dalej) – czytają ją wszyscy agenci.
Odpowiedz jednym zdaniem.`

// rotateOrchestrator zamyka sesję orkiestratora (opcjonalnie po zapisaniu notatek). Wymaga orchLock.
func (a *App) rotateOrchestrator(pid string, handoff bool, reason string) {
	s := a.store(pid)
	st0 := s.Snapshot()
	if st0.Project.OrchSession == "" {
		return
	}
	if handoff && claudeSessionExists(a.workspace(st0), st0.Project.OrchSession) {
		ws := a.workspace(st0)
		archiveOrchestratorNotes(ws)
		_, _, err := a.orchestratorRun(pid, "handoff", handoffInstruction+claudeMDSizeNote(ws), "", 0)
		if err != nil {
			s.Update(func(st *State) {
				st.AddMessage("system", "Nie udało się zapisać notatek orkiestratora: "+err.Error(), 0, "")
			})
		}
	}
	s.Update(func(st *State) {
		st.Project.OrchSession, st.Project.OrchContextTokens, st.Project.OrchSessionCost, st.Project.OrchLastAt = "", 0, 0, 0
		st.AddMessage("system", "🧹 Nowa sesja orkiestratora ("+reason+"). Ciągłość zapewniają CLAUDE.md, docs/SPEC.md, tablica i ostatnie wiadomości czatu.", 0, "")
	})
}

// orchestratorNotesBlock – notatki poprzedniej sesji orkiestratora (docs/ORCHESTRATOR_NOTES.md) dla nowej sesji,
// żeby ciągłość nie zależała od tego, czy model sam otworzy plik.
func orchestratorNotesBlock(ws string) string {
	b, err := os.ReadFile(filepath.Join(ws, "docs", "ORCHESTRATOR_NOTES.md"))
	if err != nil || strings.TrimSpace(string(b)) == "" {
		return ""
	}
	return "[NOTATKI POPRZEDNIEJ SESJI – docs/ORCHESTRATOR_NOTES.md]\n" + trunc(strings.TrimSpace(string(b)), 8000) + "\n[/NOTATKI]\n\n"
}

// freshSessionPreamble – kontekst dla nowej sesji orkiestratora, gdy projekt ma już historię.
func freshSessionPreamble(st State) string {
	if len(st.Messages) <= 1 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("[NOWA SESJA ORKIESTRATORA] Poprzednia sesja została zamknięta, by oszczędzać kontekst. Stan projektu znajdziesz w CLAUDE.md, docs/ORCHESTRATOR_NOTES.md (notatki poprzedniej sesji), docs/SPEC.md i bloku kontekstu. Ostatnie wiadomości z czatu:\n")
	msgs := st.Messages
	if len(msgs) > 10 {
		msgs = msgs[len(msgs)-10:]
	}
	for _, m := range msgs {
		fmt.Fprintf(&sb, "--- [%s]\n%s\n", m.Author, trunc(m.Text, 1500))
		if len(m.Images) > 0 {
			fmt.Fprintf(&sb, "(załączone obrazy: %s)\n", strings.Join(m.Images, ", "))
		}
	}
	sb.WriteString("[/NOWA SESJA]\n\n")
	return sb.String()
}

// orchestratorRun – pojedyncze wywołanie orkiestratora (bez rotacji).
func (a *App) orchestratorRun(pid, kind, prompt, schema string, taskID int) (*ClaudeResult, string, error) {
	s := a.store(pid)
	st := s.Snapshot()
	rc := a.roleCfg("orchestrator")
	runID := newID()
	session := st.Project.OrchSession
	resume := session != ""
	if resume {
		// historia sesji przeniesiona z innego komputera (kopia w data/) wraca tam, gdzie szuka jej CLI
		a.restoreSession(pid, a.workspace(st), session)
	}
	if resume && !claudeSessionExists(a.workspace(st), session) {
		// np. projekt przeniesiony z innego komputera – historii sesji nie ma lokalnie, więc
		// startujemy nową sesję z kontekstem z CLAUDE.md / SPEC.md / ostatnich wiadomości czatu
		s.Update(func(st *State) {
			st.Project.OrchSession, st.Project.OrchContextTokens, st.Project.OrchSessionCost, st.Project.OrchLastAt = "", 0, 0, 0
			st.AddMessage("system", "🧹 Nie znaleziono lokalnie historii sesji orkiestratora ("+session+") – np. projekt przeniesiony z innego komputera. Startuje nowa sesja; ciągłość zapewniają CLAUDE.md, docs/SPEC.md, tablica i ostatnie wiadomości czatu.", 0, "")
		})
		st = s.Snapshot()
		session, resume = "", false
	}
	preamble := ""
	if !resume {
		session = newUUID()
		preamble = freshSessionPreamble(st) + orchestratorNotesBlock(a.workspace(st))
	}
	busy := map[string]string{"chat": "Orkiestrator odpowiada…", "plan": "Orkiestrator pisze specyfikację i plan…",
		"escalation": "Orkiestrator analizuje problem z zadaniem…", "wrapup": "Orkiestrator podsumowuje projekt…",
		"handoff": "Orkiestrator zapisuje notatki przed odświeżeniem kontekstu…"}[kind]
	s.Update(func(st *State) {
		st.Runs = append(st.Runs, &Run{ID: runID, Kind: kind, TaskID: taskID, Role: "orchestrator", Model: rc.Model, SessionID: session, Status: "running", StartedAt: time.Now()})
		st.Project.Busy, st.Project.ActiveRun = busy, runID
	})
	res, err := a.runClaude(a.engine.baseCtx, ClaudeRequest{
		Dir: a.workspace(st), Model: rc.Model, Effort: rc.Effort, SystemPromptFile: a.systemPromptFile("orchestrator"), Tools: rc.Tools,
		Prompt: preamble + boardContext(st) + prompt, SessionID: session, Resume: resume, Schema: schema, OnEvent: a.logger(pid, runID),
	})
	if res != nil && res.SessionID != "" {
		a.backupSession(pid, a.workspace(st), res.SessionID)
	}
	s.Update(func(st *State) {
		if res != nil && res.SessionID != "" && st.Project.OrchSession == "" {
			st.Project.OrchSession = res.SessionID
		}
		r := st.Run(runID)
		now := time.Now()
		r.EndedAt = &now
		r.Status = "ok"
		if res != nil && st.Project.OrchSession == session {
			st.Project.OrchLastAt = now.Unix() // wywołanie odświeżyło cache tej sesji
		}
		if res != nil {
			// CLI podaje koszt narastająco dla całej sesji – liczymy przyrost
			delta := res.CostUSD - st.Project.OrchSessionCost
			if delta < 0 || !resume {
				delta = res.CostUSD
			}
			if res.CostUSD > 0 {
				st.Project.OrchSessionCost = res.CostUSD
			}
			r.CostUSD = delta
			st.Project.CostUSD += delta
			if res.Tokens.total() > 0 {
				tk := res.Tokens
				r.Tokens = &tk
			}
			if res.ContextTokens > 0 {
				r.Context = res.ContextTokens
				st.Project.OrchContextTokens = res.ContextTokens
			}
		}
		switch {
		case res != nil && res.RateLimited:
			r.Status = "rate_limited"
		case err != nil || (res != nil && res.IsError):
			r.Status = "error"
		}
		if st.Project.ActiveRun == runID {
			st.Project.Busy, st.Project.ActiveRun = "", ""
		}
	})
	if err == nil && res.IsError {
		err = fmt.Errorf("%s", trunc(res.Text, 1000))
	}
	if res != nil && res.RateLimited {
		err = fmt.Errorf("osiągnięto limit użycia Claude%s", resetInfo(res.ResetsAt))
	}
	return res, runID, err
}

// ResetOrchestrator – ręczne odświeżenie kontekstu (z zapisem notatek).
func (a *App) ResetOrchestrator(pid string, handoff bool, reason string) {
	mu := a.orchLock(pid)
	mu.Lock()
	defer mu.Unlock()
	a.rotateOrchestrator(pid, handoff, reason)
}

func resetInfo(ts int64) string {
	if ts <= 0 {
		return ""
	}
	return " (odnowienie ok. " + time.Unix(ts, 0).Format("15:04") + ")"
}

// OrchestratorTurn – wiadomość w czacie do orkiestratora.
func (a *App) OrchestratorTurn(pid, kind, prompt string) {
	mu := a.orchLock(pid)
	mu.Lock()
	defer mu.Unlock()
	s := a.store(pid)
	if s == nil { // projekt usunięty
		return
	}
	res, runID, err := a.orchestratorCall(pid, kind, prompt, "", 0)
	if err != nil {
		s.Update(func(st *State) { st.AddMessage("system", "Błąd orkiestratora: "+err.Error(), 0, runID) })
		return
	}
	text, actions := extractActions(res.Text)
	if strings.TrimSpace(text) == "" && len(actions) == 0 {
		text = "⚠ Orkiestrator nie zwrócił treści odpowiedzi (szczegóły w Historii). Wyślij wiadomość ponownie."
	}
	// zmiany na tablicy z rozmowy nie wchodzą od razu – użytkownik dostaje je jako propozycję do zatwierdzenia
	var board []Action
	if kind == "chat" {
		var rest []Action
		for _, act := range actions {
			if needsApproval(act) {
				board = append(board, act)
			} else {
				rest = append(rest, act)
			}
		}
		actions = rest
	}
	if strings.TrimSpace(text) == "" && len(board) > 0 {
		text = "Proponuję zmiany na tablicy:"
	}
	var notes []string
	kick := false
	s.Update(func(st *State) {
		if strings.TrimSpace(text) != "" {
			st.AddMessage("orchestrator", strings.TrimSpace(text), 0, runID)
		}
		if len(board) > 0 {
			// nowa propozycja zastępuje wcześniejsze nierozpatrzone
			for i := range st.Messages {
				if p := st.Messages[i].Proposal; p != nil && p.Status == "pending" {
					p.Status = "superseded"
				}
			}
			st.Messages[len(st.Messages)-1].Proposal = &Proposal{Actions: board, Status: "pending"}
		}
		for _, act := range actions {
			note, k := a.applyAction(st, act)
			if note != "" {
				notes = append(notes, note)
			}
			kick = kick || k
		}
		if len(notes) > 0 {
			st.AddMessage("system", "Wykonane akcje:\n• "+strings.Join(notes, "\n• "), 0, runID)
		}
	})
	if kick {
		a.engine.Ensure(pid)
	}
}

type Action struct {
	Type        string   `json:"type"`
	ID          int      `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Acceptance  []string `json:"acceptance"`
	Role        string   `json:"role"`
	DependsOn   []int    `json:"depends_on"`
	NotBefore   string   `json:"not_before"` // add_task/update_task: termin „nie wcześniej niż” (RRRR-MM-DD [GG:MM]); "none" usuwa
	Answer      string   `json:"answer"`
	// run_background
	Command    string `json:"command"`
	Then       string `json:"then"`
	TimeoutMin int    `json:"timeout_min"`
}

// needsApproval – akcje zmieniające tablicę zadań; z czatu wykonywane dopiero po akceptacji użytkownika.
func needsApproval(act Action) bool {
	switch act.Type {
	case "add_task", "update_task", "cancel_task":
		return true
	}
	return false
}

// DecideProposal – użytkownik zatwierdza albo odrzuca propozycję zmian na tablicy z wiadomości mid.
func (a *App) DecideProposal(pid, mid string, approve bool) error {
	s := a.store(pid)
	var err error
	kick := false
	s.Update(func(st *State) {
		var p *Proposal
		for i := range st.Messages {
			if st.Messages[i].ID == mid {
				p = st.Messages[i].Proposal
			}
		}
		switch {
		case p == nil:
			err = fmt.Errorf("brak propozycji")
			return
		case p.Status != "pending":
			err = fmt.Errorf("propozycja została już rozpatrzona")
			return
		case !approve:
			p.Status = "rejected"
			st.Project.ProposalNotes = append(st.Project.ProposalNotes,
				"Użytkownik ODRZUCIŁ Twoją ostatnią propozycję zmian na tablicy – nic nie zostało dodane ani zmienione.")
			st.AddMessage("system", "Propozycja zmian na tablicy odrzucona.", 0, "")
			return
		}
		p.Status = "approved"
		var notes []string
		for _, act := range p.Actions {
			note, k := a.applyAction(st, act)
			if note != "" {
				notes = append(notes, note)
			}
			kick = kick || k
		}
		st.Project.ProposalNotes = append(st.Project.ProposalNotes,
			"Użytkownik ZATWIERDZIŁ Twoją propozycję zmian na tablicy ("+strings.Join(notes, "; ")+").")
		if len(notes) > 0 {
			st.AddMessage("system", "Zatwierdzono – wykonane akcje:\n• "+strings.Join(notes, "\n• "), 0, "")
		}
	})
	if kick {
		a.engine.Ensure(pid)
	}
	return err
}

// takeProposalNotes – zabiera (i czyści) informacje o decyzjach użytkownika, by przekazać je orkiestratorowi.
func takeProposalNotes(s *ProjectStore) string {
	var out []string
	s.Update(func(st *State) {
		out = st.Project.ProposalNotes
		st.Project.ProposalNotes = nil
	})
	if len(out) == 0 {
		return ""
	}
	return "[INFORMACJA FABRYKI] " + strings.Join(out, " ") + "\n\n"
}

var actionsRe = regexp.MustCompile(`(?s)<factory-actions>(.*?)</factory-actions>`)

func extractActions(text string) (string, []Action) {
	var out []Action
	for _, m := range actionsRe.FindAllStringSubmatch(text, -1) {
		body := strings.TrimSpace(m[1])
		body = strings.TrimPrefix(body, "```json")
		body = strings.Trim(body, "`\n\r ")
		var acts []Action
		if json.Unmarshal([]byte(body), &acts) == nil {
			out = append(out, acts...)
			continue
		}
		var one Action
		if json.Unmarshal([]byte(body), &one) == nil {
			out = append(out, one)
		}
	}
	return actionsRe.ReplaceAllString(text, ""), out
}

// applyAction – zwraca opis i informację, czy trzeba obudzić silnik.
func (a *App) applyAction(st *State, act Action) (string, bool) {
	switch act.Type {
	case "ready_for_spec":
		st.Project.ReadyForSpec = true
		return "wywiad zakończony – można generować specyfikację i plan", false
	case "add_task":
		if act.Title == "" {
			return "", false
		}
		t := st.NewTask(act.Title, act.Description, act.Acceptance, act.Role, act.DependsOn)
		res := fmt.Sprintf("dodano zadanie #%d %s", t.ID, t.Title)
		if act.NotBefore != "" {
			if ts, err := parseNotBefore(act.NotBefore); err != nil {
				res += " (" + err.Error() + " – zadanie bez terminu)"
			} else {
				t.NotBefore = ts
				res += " z terminem od " + fmtNotBefore(ts)
			}
		}
		return res, st.Project.Phase == "running"
	case "update_task":
		t := st.Task(act.ID)
		if t == nil {
			return fmt.Sprintf("brak zadania #%d", act.ID), false
		}
		if act.Title != "" {
			t.Title = act.Title
		}
		if act.Description != "" {
			t.Description = act.Description
		}
		if len(act.Acceptance) > 0 {
			t.Acceptance = act.Acceptance
		}
		if act.Role != "" && act.Role != t.Role && t.Stage == 0 {
			t.Role, t.Pipeline = act.Role, pipelineFor(act.Role)
		}
		wake := false
		switch nb := strings.TrimSpace(act.NotBefore); {
		case nb == "":
		case strings.EqualFold(nb, "none"):
			t.NotBefore, wake = 0, true
		default:
			if ts, err := parseNotBefore(nb); err == nil {
				t.NotBefore = ts
			} else {
				return fmt.Sprintf("zadanie #%d: %v", t.ID, err), false
			}
		}
		t.UpdatedAt = time.Now()
		return fmt.Sprintf("zaktualizowano zadanie #%d", t.ID), wake && st.Project.Phase == "running"
	case "answer_task":
		t := st.Task(act.ID)
		if t == nil {
			return fmt.Sprintf("brak zadania #%d", act.ID), false
		}
		unblock(t, "orchestrator", "Odpowiedź: "+act.Answer)
		return fmt.Sprintf("odblokowano zadanie #%d", t.ID), true
	case "cancel_task":
		t := st.Task(act.ID)
		if t == nil {
			return "", false
		}
		t.Status = "cancelled"
		return fmt.Sprintf("anulowano zadanie #%d", t.ID), true
	case "pause":
		if st.Project.Phase == "running" {
			st.Project.Phase = "paused"
			st.Project.PauseReason = "Wstrzymane przez orkiestratora na prośbę użytkownika."
			go a.engine.Stop(st.Project.ID)
			return "wstrzymano realizację", false
		}
	case "run_background":
		return a.newBackgroundJob(st, act), false
	case "resume":
		if hasOpenTasks(st) {
			st.Project.Phase = "running"
			st.Project.PauseReason = ""
			return "wznowiono realizację", true
		}
	}
	return "", false
}

func hasOpenTasks(st *State) bool {
	for _, t := range st.Tasks {
		if t.Status != "done" && t.Status != "cancelled" {
			return true
		}
	}
	return false
}

func hasBlockedTasks(st *State) bool {
	for _, t := range st.Tasks {
		if t.Status == "blocked" {
			return true
		}
	}
	return false
}

func unblock(t *Task, author, text string) {
	t.Comments = append(t.Comments, Comment{Author: author, Text: text, Time: time.Now()})
	t.Question = ""
	t.Attempts = 0
	t.Status = idleStatus(t)
	t.UpdatedAt = time.Now()
}

// ---- Plan ----

type planOut struct {
	Summary      string        `json:"summary"`
	Requirements []Requirement `json:"requirements"`
	Tasks        []struct {
		Key         string   `json:"key"`
		Title       string   `json:"title"`
		Description string   `json:"description"`
		Acceptance  []string `json:"acceptance"`
		Role        string   `json:"role"`
		DependsOn   []string `json:"depends_on"`
	} `json:"tasks"`
}

func (a *App) GeneratePlan(pid string) {
	mu := a.orchLock(pid)
	mu.Lock()
	defer mu.Unlock()
	s := a.store(pid)
	prev := s.Snapshot().Project.Phase
	s.Update(func(st *State) {
		st.Project.Phase = "planning"
		st.AddMessage("system", "Generuję specyfikację i plan zadań…", 0, "")
	})
	res, runID, err := a.orchestratorCall(pid, "plan", planInstruction, planSchema, 0)
	var plan planOut
	if err == nil {
		raw := res.Structured
		if len(raw) == 0 {
			raw = json.RawMessage(res.Text)
		}
		if jerr := json.Unmarshal(raw, &plan); jerr != nil || len(plan.Tasks) == 0 {
			err = fmt.Errorf("nie udało się odczytać planu: %v", jerr)
		}
	}
	if err != nil {
		s.Update(func(st *State) {
			st.Project.Phase = prev
			st.AddMessage("system", "Błąd generowania planu: "+err.Error(), 0, runID)
		})
		return
	}
	s.Update(func(st *State) {
		// zastępujemy zadania, których nikt jeszcze nie ruszał
		var kept []*Task
		for _, t := range st.Tasks {
			if len(t.Runs) > 0 {
				kept = append(kept, t)
			}
		}
		st.Tasks = kept
		keyToID := map[string]int{}
		created := []*Task{}
		for _, pt := range plan.Tasks {
			t := st.NewTask(pt.Title, pt.Description, pt.Acceptance, pt.Role, nil)
			keyToID[pt.Key] = t.ID
			created = append(created, t)
		}
		for i, pt := range plan.Tasks {
			for _, k := range pt.DependsOn {
				if id, ok := keyToID[k]; ok && id != created[i].ID {
					created[i].DependsOn = append(created[i].DependsOn, id)
				}
			}
		}
		st.Project.PlanSummary = plan.Summary
		st.Project.Requirements = plan.Requirements
		st.Project.Phase = "review"
		msg := "📋 Plan gotowy (" + fmt.Sprint(len(created)) + " zadań).\n\n" + plan.Summary
		if len(plan.Requirements) > 0 {
			msg += "\n\nPotrzebuję od Ciebie:"
			for _, r := range plan.Requirements {
				msg += "\n- " + r.Text
				if r.How != "" {
					msg += " (" + r.How + ")"
				}
			}
		}
		msg += "\n\nSpecyfikacja jest w zakładce Pamięć (docs/SPEC.md). Sprawdź tablicę – możesz edytować zadania – i kliknij „Zatwierdź i uruchom”. Zmiany możesz też opisać w czacie."
		st.AddMessage("orchestrator", msg, 0, runID)
	})
}
