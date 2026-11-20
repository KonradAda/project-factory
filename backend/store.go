package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// ---- Model danych ----

type Requirement struct {
	Text string `json:"text"`
	How  string `json:"how"`
	Done bool   `json:"done"`
}

type Project struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Idea      string `json:"idea"`
	Phase     string `json:"phase"`            // interview | planning | review | running | paused | done
	Workspace string `json:"workspace"`        // nazwa katalogu w workspaces/ albo ścieżka bezwzględna (projekt zewnętrzny edytowany w miejscu)
	Source    string `json:"source,omitempty"` // import: skąd pochodzi kod (adres repo albo folder); pusty = projekt od zera
	// "▶ Uruchom" / "🌐 Otwórz": skrypt uruchamiający aplikację (ścieżka względem katalogu projektu albo bezwzględna) i jej adres
	RunScript string `json:"runScript,omitempty"`
	AppURL    string `json:"appUrl,omitempty"`
	// aplikacja uruchomiona przyciskiem ▶ działa (proces śledzony do restartu Fabryki)
	AppRunning  bool   `json:"appRunning,omitempty"`
	OrchSession string `json:"orchSession"`
	// rozmiar kontekstu sesji orkiestratora i jej skumulowany koszt (CLI raportuje koszt narastająco)
	OrchContextTokens int     `json:"orchContextTokens"`
	OrchSessionCost   float64 `json:"orchSessionCost"`
	// koniec ostatniego wywołania sesji orkiestratora (unix sec) – od niego liczy się 1 h życia cache promptu
	OrchLastAt   int64         `json:"orchLastAt"`
	ReadyForSpec bool          `json:"readyForSpec"`
	PlanSummary  string        `json:"planSummary"`
	Requirements []Requirement `json:"requirements"`
	PausedUntil  int64         `json:"pausedUntil"` // unix sec, 0 = brak
	PauseReason  string        `json:"pauseReason"`
	// "wstrzymaj po zadaniu": silnik dokończy zadania z PauseAfterTasks (te w toku w chwili kliknięcia), nowych nie zacznie
	PauseRequested  bool  `json:"pauseRequested"`
	PauseAfterTasks []int `json:"pauseAfterTasks"`
	// liczba zadań realizowanych równolegle (0/1 = po kolei, w katalogu projektu; >1 = każde w osobnym git worktree)
	MaxParallel int `json:"maxParallel"`
	// PortabilityCheck – dodano już zadanie weryfikacji przenośności (raz na projekt, przed podsumowaniem)
	PortabilityCheck bool `json:"portabilityCheck"`
	// LastWrapup – czas ostatniego podsumowania etapu (unix); bez nowej pracy od tej chwili nie powtarzamy podsumowania
	LastWrapup int64 `json:"lastWrapup,omitempty"`
	// ProposalNotes – decyzje użytkownika o propozycjach zmian na tablicy, przekazywane orkiestratorowi przy następnej wiadomości
	ProposalNotes []string `json:"proposalNotes,omitempty"`
	// Busy/ActiveRun – praca orkiestratora; Workers – agenci aktualnie pracujący nad zadaniami
	Busy       string    `json:"busy"`
	ActiveRun  string    `json:"activeRun"`
	Workers    []Worker  `json:"workers"`
	Waiting    bool      `json:"waiting"`
	CostUSD    float64   `json:"costUsd"`
	NextTaskID int       `json:"nextTaskId"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

type Message struct {
	ID     string    `json:"id"`
	Author string    `json:"author"` // user | orchestrator | system | <rola agenta>
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
	TaskID int       `json:"taskId,omitempty"`
	RunID  string    `json:"runId,omitempty"`
	// Images – obrazy załączone przez użytkownika (nazwy plików w data/projects/<id>/uploads/)
	Images []string `json:"images,omitempty"`
	// Proposal – zmiany na tablicy zaproponowane przez orkiestratora w czacie; wykonywane dopiero po akceptacji użytkownika
	Proposal *Proposal `json:"proposal,omitempty"`
}

// Proposal – propozycja zmian na tablicy (add_task/update_task/cancel_task) czekająca na decyzję użytkownika.
type Proposal struct {
	Actions []Action `json:"actions"`
	Status  string   `json:"status"` // pending | approved | rejected | superseded
}

type Comment struct {
	Author string    `json:"author"`
	Text   string    `json:"text"`
	Time   time.Time `json:"time"`
	RunID  string    `json:"runId,omitempty"` // uruchomienie agenta, które dodało wpis (do pokazania zużytych tokenów)
}

type Task struct {
	ID          int      `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Acceptance  []string `json:"acceptance"`
	Role        string   `json:"role"` // developer | analyst | tester
	DependsOn   []int    `json:"dependsOn"`
	Status      string   `json:"status"` // todo | in_progress | review | testing | blocked | done | cancelled
	Pipeline    []string `json:"pipeline"`
	Stage       int      `json:"stage"`
	Attempts    int      `json:"attempts"`
	Escalations int      `json:"escalations"`
	Question    string   `json:"question"`
	Paused      bool     `json:"paused"` // etap przerwany (pauza/restart) – zadanie zostaje w swojej kolumnie
	// Held: odłożone przez użytkownika ("pomiń na razie") – silnik go nie bierze, postęp (etap, worktree) zostaje
	Held bool `json:"held,omitempty"`
	// NotBefore: termin (unix) – wcześniej silnik nie bierze zadania ani zadań od niego zależnych (schedule.go)
	NotBefore int64 `json:"notBefore,omitempty"`
	// Mode: "" (nierozpoczęte) | inplace (w katalogu projektu) | worktree (osobny git worktree, scalany po zakończeniu)
	Mode      string    `json:"mode,omitempty"`
	Worktree  string    `json:"worktree,omitempty"`
	Branch    string    `json:"branch,omitempty"`
	Conflicts []string  `json:"conflicts,omitempty"` // pliki z konfliktem scalania do rozwiązania przez developera
	Comments  []Comment `json:"comments"`
	Runs      []string  `json:"runs"`
	// Sessions – ostatnia sesja Claude per rola (developer/reviewer); przy kolejnej próbie zadania sesja jest wznawiana
	// z samymi nowymi uwagami zamiast od zera (agent zna już kod – mniej tokenów)
	Sessions  map[string]StageSession `json:"sessions,omitempty"`
	CreatedAt time.Time               `json:"createdAt"`
	UpdatedAt time.Time               `json:"updatedAt"`
}

type StageSession struct {
	ID       string  `json:"id"`
	Context  int     `json:"context"`  // rozmiar kontekstu sesji po ostatnim uruchomieniu
	Comments int     `json:"comments"` // liczba wpisów w historii zadania w chwili startu tego uruchomienia
	Cost     float64 `json:"cost"`     // koszt narastający sesji (CLI raportuje go łącznie dla wznowionej sesji)
}

type Run struct {
	ID        string     `json:"id"`
	Kind      string     `json:"kind"` // chat | plan | task | escalation | wrapup
	TaskID    int        `json:"taskId,omitempty"`
	Role      string     `json:"role"`
	Model     string     `json:"model"`
	SessionID string     `json:"sessionId"`
	Status    string     `json:"status"` // running | ok | error | rate_limited | cancelled | interrupted
	Summary   string     `json:"summary"`
	CostUSD   float64    `json:"costUsd"`
	Context   int        `json:"contextTokens"`
	Tokens    *Tokens    `json:"tokens,omitempty"` // zużycie tokenów w tym uruchomieniu
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt,omitempty"`
}

type Worker struct {
	TaskID int    `json:"taskId"`
	RunID  string `json:"runId"`
	Role   string `json:"role"`
	Text   string `json:"text"`
}

func (p *Project) parallel() int {
	if p.MaxParallel < 1 {
		return 1
	}
	return p.MaxParallel
}

type State struct {
	Project  Project   `json:"project"`
	Messages []Message `json:"messages"`
	Tasks    []*Task   `json:"tasks"`
	Runs     []*Run    `json:"runs"`
	Jobs     []*BgJob  `json:"jobs,omitempty"` // zadania w tle zlecone przez orkiestratora
}

func (st *State) Task(id int) *Task {
	for _, t := range st.Tasks {
		if t.ID == id {
			return t
		}
	}
	return nil
}

func (st *State) Run(id string) *Run {
	for _, r := range st.Runs {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (st *State) AddMessage(author, text string, taskID int, runID string) {
	st.Messages = append(st.Messages, Message{ID: newID(), Author: author, Text: text, Time: time.Now(), TaskID: taskID, RunID: runID})
}

func (st *State) NewTask(title, desc string, acc []string, role string, deps []int) *Task {
	if role == "" {
		role = "developer"
	}
	st.Project.NextTaskID++
	t := &Task{
		ID: st.Project.NextTaskID, Title: title, Description: desc, Acceptance: acc, Role: role,
		DependsOn: deps, Status: "todo", Pipeline: pipelineFor(role),
		CreatedAt: time.Now(), UpdatedAt: time.Now(),
	}
	st.Tasks = append(st.Tasks, t)
	return t
}

func pipelineFor(role string) []string {
	switch role {
	case "analyst":
		return []string{"analyst"}
	case "tester":
		return []string{"tester"}
	default:
		return []string{"developer", "reviewer", "tester"}
	}
}

// idleStatus – kolumna na tablicy dla zadania, które czeka na swój etap.
func idleStatus(t *Task) string {
	if t.Stage >= len(t.Pipeline) {
		return "done"
	}
	switch t.Pipeline[t.Stage] {
	case "reviewer":
		return "review"
	case "tester":
		if t.Stage > 0 {
			return "testing"
		}
	}
	if t.Attempts > 0 || len(t.Conflicts) > 0 {
		return "in_progress"
	}
	return "todo"
}

func activeStatus(role string) string {
	switch role {
	case "reviewer":
		return "review"
	case "tester":
		return "testing"
	}
	return "in_progress"
}

// ---- Persistencja ----

type ProjectStore struct {
	mu      sync.Mutex
	st      *State
	path    string
	app     *App
	deleted bool // projekt usunięty – spóźnione zapisy z goroutines nie odtwarzają pliku stanu
}

func (s *ProjectStore) Read(fn func(st *State)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fn(s.st)
}

func (s *ProjectStore) Update(fn func(st *State)) {
	s.mu.Lock()
	fn(s.st)
	s.st.Project.UpdatedAt = time.Now()
	err := s.saveLocked()
	pid := s.st.Project.ID
	s.mu.Unlock()
	if err != nil {
		fmt.Println("state save error:", err)
	}
	s.app.hub.Pub("changed", map[string]any{"projectId": pid})
}

func (s *ProjectStore) Snapshot() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	b, _ := json.Marshal(s.st)
	var out State
	_ = json.Unmarshal(b, &out)
	if out.Messages == nil {
		out.Messages = []Message{}
	}
	if out.Tasks == nil {
		out.Tasks = []*Task{}
	}
	if out.Runs == nil {
		out.Runs = []*Run{}
	}
	return out
}

func (s *ProjectStore) saveLocked() error {
	if s.deleted {
		return nil
	}
	b, err := json.MarshalIndent(s.st, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func loadState(path string) (*State, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var st State
	if err := json.Unmarshal(b, &st); err != nil {
		return nil, err
	}
	return &st, nil
}

// ---- Pomocnicze ----

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func newUUID() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

func trunc(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// Tokens – zużycie tokenów jednego uruchomienia agenta (wg usage z wyniku CLI).
type Tokens struct {
	Input       int `json:"input"`       // wejście bez cache
	CacheCreate int `json:"cacheCreate"` // zapis do cache (wejście)
	CacheRead   int `json:"cacheRead"`   // odczyt z cache (wejście, tanie)
	Output      int `json:"output"`      // wyjście (w tym myślenie)
}

func (t *Tokens) add(o Tokens) {
	t.Input += o.Input
	t.CacheCreate += o.CacheCreate
	t.CacheRead += o.CacheRead
	t.Output += o.Output
}

func (t Tokens) total() int { return t.Input + t.CacheCreate + t.CacheRead + t.Output }
