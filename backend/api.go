package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ---- SSE hub ----

type Hub struct {
	mu   sync.Mutex
	subs map[chan []byte]struct{}
}

func NewHub() *Hub { return &Hub{subs: map[chan []byte]struct{}{}} }

func (h *Hub) Sub() chan []byte {
	ch := make(chan []byte, 256)
	h.mu.Lock()
	h.subs[ch] = struct{}{}
	h.mu.Unlock()
	return ch
}

func (h *Hub) Unsub(ch chan []byte) {
	h.mu.Lock()
	delete(h.subs, ch)
	h.mu.Unlock()
}

func (h *Hub) Pub(event string, data any) {
	b, _ := json.Marshal(data)
	msg := []byte(fmt.Sprintf("event: %s\ndata: %s\n\n", event, b))
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.subs {
		select {
		case ch <- msg:
		default:
		}
	}
}

// ---- HTTP ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func fail(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(r.Body).Decode(v)
}

var memoryFiles = map[string]string{
	"memory":       "CLAUDE.md",
	"spec":         "docs/SPEC.md",
	"progress":     "docs/PROGRESS.md",
	"readme":       "README.md",
	"setup":        "docs/SETUP.md",
	"decisions":    "docs/DECISIONS.md",
	"architecture": "docs/ARCHITECTURE.md",
	"notes":        "docs/ORCHESTRATOR_NOTES.md",
	"history":      "docs/HISTORY.md",
}

func (a *App) routes(mux *http.ServeMux) {
	a.registerPublish(mux)
	a.registerLaunch(mux)
	mux.HandleFunc("GET /api/events", a.handleEvents)

	mux.HandleFunc("GET /api/projects", func(w http.ResponseWriter, r *http.Request) {
		out := []Project{}
		for _, s := range a.allStores() {
			out = append(out, s.Snapshot().Project)
		}
		writeJSON(w, 200, out)
	})

	mux.HandleFunc("POST /api/projects", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Name, Idea string
			Profile    ProjectProfile
		}
		if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Idea) == "" {
			fail(w, 400, "podaj nazwę i opis pomysłu")
			return
		}
		s, err := a.CreateProject(strings.TrimSpace(in.Name), strings.TrimSpace(in.Idea), in.Profile)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, 201, s.Snapshot().Project)
	})

	mux.HandleFunc("POST /api/projects/import", func(w http.ResponseWriter, r *http.Request) {
		var in importReq
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		s, err := a.ImportProject(in)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		writeJSON(w, 201, s.Snapshot().Project)
	})

	mux.HandleFunc("DELETE /api/projects/{id}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		msg, err := a.DeleteProject(r.PathValue("id"), r.URL.Query().Get("code") == "1")
		if err != nil {
			fail(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"message": msg})
	}))

	mux.HandleFunc("GET /api/projects/{id}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		st := s.Snapshot()
		writeJSON(w, 200, map[string]any{"state": st, "engineRunning": a.engine.IsRunning(st.Project.ID)})
	}))

	mux.HandleFunc("POST /api/projects/{id}/chat", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in struct {
			Text   string
			Grill  bool
			Images []ImageIn
		}
		r.Body = http.MaxBytesReader(w, r.Body, 120<<20)
		if err := readJSON(r, &in); err != nil || (strings.TrimSpace(in.Text) == "" && !in.Grill && len(in.Images) == 0) {
			fail(w, 400, "pusta wiadomość")
			return
		}
		pid := r.PathValue("id")
		images, err := a.saveImages(pid, in.Images)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		text := strings.TrimSpace(in.Text)
		if text == "" && len(images) > 0 {
			text = "(obraz bez opisu)"
		}
		grill := in.Grill || wantsGrill(text)
		shown := text
		if in.Grill {
			shown = strings.TrimSpace("🔥 Przemagluj mnie\n" + text)
		}
		s.Update(func(st *State) {
			st.AddMessage("user", shown, 0, "")
			st.Messages[len(st.Messages)-1].Images = images
		})
		prompt := takeProposalNotes(s) + "Wiadomość użytkownika:\n" + text + a.imagesPromptNote(pid, images)
		if grill {
			prompt = grillInstruction + "\n\n" + prompt
		}
		go a.OrchestratorTurn(pid, "chat", prompt)
		writeJSON(w, 202, map[string]string{"ok": "1"})
	}))

	// propozycja zmian na tablicy z czatu – akceptacja / odrzucenie
	mux.HandleFunc("POST /api/projects/{id}/messages/{mid}/proposal", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in struct{ Approve bool }
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if err := a.DecideProposal(r.PathValue("id"), r.PathValue("mid"), in.Approve); err != nil {
			fail(w, 409, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	// zadania w tle
	mux.HandleFunc("POST /api/projects/{id}/jobs/{jid}/cancel", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		if !a.cancelJob(r.PathValue("jid")) {
			fail(w, 409, "zadanie nie działa")
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))
	mux.HandleFunc("GET /api/projects/{id}/jobs/{jid}/log", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		jid := r.PathValue("jid")
		if st := s.Snapshot(); st.Job(jid) == nil {
			fail(w, 404, "brak zadania")
			return
		}
		writeJSON(w, 200, map[string]string{"log": tailFile(a.jobLogPath(r.PathValue("id"), jid), 200)})
	}))

	mux.HandleFunc("GET /api/projects/{id}/uploads/{name}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		a.serveUpload(w, r)
	}))

	mux.HandleFunc("POST /api/projects/{id}/plan", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		ph := s.Snapshot().Project.Phase
		if ph == "running" || ph == "planning" {
			fail(w, 409, "nie można teraz generować planu (faza: "+ph+")")
			return
		}
		go a.GeneratePlan(r.PathValue("id"))
		writeJSON(w, 202, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("POST /api/projects/{id}/start", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		pid := r.PathValue("id")
		ok, fromReview := false, false
		s.Update(func(st *State) {
			if !hasOpenTasks(st) || st.Project.Phase == "planning" || st.Project.Phase == "interview" && len(st.Tasks) == 0 {
				return
			}
			if st.Project.Phase == "review" {
				fromReview = true
				st.AddMessage("system", "🚀 Plan zatwierdzony – startuję realizację.", 0, "")
				appendProgress(a.workspace(*st), fmt.Sprintf("- %s · Plan zatwierdzony (%d zadań), start realizacji", time.Now().Format("2006-01-02 15:04"), len(st.Tasks)))
			} else {
				st.AddMessage("system", "▶ Wznawiam realizację.", 0, "")
			}
			st.Project.Phase = "running"
			st.Project.PauseRequested, st.Project.PauseAfterTasks = false, nil
			st.Project.PauseReason = ""
			st.Project.PausedUntil = 0
			if strings.HasPrefix(st.Project.Busy, limitWaitLabel) {
				st.Project.Busy = "" // wznowienie ręczne przerywa czekanie na limit
			}
			st.Project.Waiting = false
			ok = true
		})
		if !ok {
			fail(w, 409, "brak otwartych zadań do realizacji")
			return
		}
		if fromReview {
			// plan zapisany w SPEC.md/CLAUDE.md – realizację zaczynamy z czystym kontekstem orkiestratora
			go a.ResetOrchestrator(pid, false, "plan zatwierdzony")
		}
		a.engine.Ensure(pid)
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("POST /api/projects/{id}/orchestrator/reset", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		go a.ResetOrchestrator(r.PathValue("id"), true, "odświeżenie na żądanie")
		writeJSON(w, 202, map[string]string{"ok": "1"})
	}))

	// "wstrzymaj po zadaniu" – przełącznik (drugie kliknięcie anuluje)
	mux.HandleFunc("POST /api/projects/{id}/pause-after-task", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		s.Update(func(st *State) {
			if st.Project.Phase != "running" {
				return
			}
			if st.Project.PauseRequested {
				st.Project.PauseRequested, st.Project.PauseAfterTasks = false, nil
				st.AddMessage("system", "↩ Anulowano wstrzymanie po zadaniu – praca idzie dalej normalnie.", 0, "")
				return
			}
			var tids []int
			for _, w := range st.Project.Workers {
				if !containsInt(tids, w.TaskID) {
					tids = append(tids, w.TaskID)
				}
			}
			if len(tids) == 0 { // między etapami – zadanie rozpoczęte, które silnik weźmie jako następne
				if t := nextTask(st); t != nil && (t.Stage > 0 || t.Attempts > 0) {
					tids = append(tids, t.ID)
				}
			}
			st.Project.PauseRequested, st.Project.PauseAfterTasks = true, tids
			if len(tids) > 0 {
				ids := make([]string, len(tids))
				for i, id := range tids {
					ids[i] = fmt.Sprintf("#%d", id)
				}
				st.AddMessage("system", "⏯ Wstrzymam realizację po zakończeniu zadań w toku: "+strings.Join(ids, ", ")+".", 0, "")
			} else {
				st.AddMessage("system", "⏯ Wstrzymam realizację przed rozpoczęciem następnego zadania.", 0, "")
			}
		})
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("POST /api/projects/{id}/pause", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		s.Update(func(st *State) {
			if st.Project.Phase == "running" {
				st.Project.Phase = "paused"
				st.Project.PauseRequested, st.Project.PauseAfterTasks = false, nil
				st.Project.PauseReason = "Wstrzymane ręcznie."
				st.AddMessage("system", "⏸ Realizacja wstrzymana.", 0, "")
			}
		})
		a.engine.Stop(r.PathValue("id"))
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	// liczba agentów pracujących równolegle nad zadaniami projektu
	mux.HandleFunc("PUT /api/projects/{id}/parallel", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in struct{ N int }
		if err := readJSON(r, &in); err != nil || in.N < 1 || in.N > maxParallelLimit {
			fail(w, 400, fmt.Sprintf("liczba agentów: 1–%d", maxParallelLimit))
			return
		}
		s.Update(func(st *State) {
			if st.Project.parallel() == in.N {
				return
			}
			st.Project.MaxParallel = in.N
			if in.N == 1 {
				st.AddMessage("system", "⚙ Realizacja po kolei (1 agent). Zadania już rozpoczęte w osobnych worktree zostaną w nich dokończone i scalone.", 0, "")
			} else {
				st.AddMessage("system", fmt.Sprintf("⚙ Równolegle pracuje do %d agentów – każde nowe zadanie w osobnym git worktree, scalane po zakończeniu.", in.N), 0, "")
			}
		})
		if s.Snapshot().Project.Phase == "running" {
			a.engine.Ensure(r.PathValue("id"))
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("PUT /api/projects/{id}/requirements", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in []Requirement
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		s.Update(func(st *State) { st.Project.Requirements = in })
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	// zadania
	mux.HandleFunc("POST /api/projects/{id}/tasks", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in Task
		if err := readJSON(r, &in); err != nil || in.Title == "" {
			fail(w, 400, "podaj tytuł")
			return
		}
		var t *Task
		s.Update(func(st *State) {
			t = st.NewTask(in.Title, in.Description, in.Acceptance, in.Role, in.DependsOn)
			t.NotBefore = in.NotBefore
		})
		if s.Snapshot().Project.Phase == "running" {
			a.engine.Ensure(r.PathValue("id"))
		}
		writeJSON(w, 201, t)
	}))

	mux.HandleFunc("PUT /api/projects/{id}/tasks/{tid}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		tid, _ := strconv.Atoi(r.PathValue("tid"))
		var in struct {
			Title, Description, Role, Status string
			Acceptance                       []string
			DependsOn                        []int
			NotBefore                        *int64 // nil = bez zmiany, 0 = bez terminu
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		found := false
		s.Update(func(st *State) {
			t := st.Task(tid)
			if t == nil {
				return
			}
			found = true
			t.Title, t.Description, t.Acceptance, t.DependsOn = in.Title, in.Description, in.Acceptance, in.DependsOn
			if in.NotBefore != nil {
				t.NotBefore = *in.NotBefore
			}
			if in.Role != "" && in.Role != t.Role {
				t.Role, t.Pipeline, t.Stage = in.Role, pipelineFor(in.Role), 0
				t.Status = idleStatus(t)
			}
			switch in.Status {
			case "todo": // reset
				t.Stage, t.Attempts, t.Question = 0, 0, ""
				t.Status = "todo"
				if !taskInFlight(st, tid) { // praca od zera – worktree zostanie usunięty
					t.Mode, t.Conflicts = "", nil
				}
			case "done", "cancelled":
				t.Status = in.Status
			}
			t.UpdatedAt = time.Now()
		})
		if !found {
			fail(w, 404, "brak zadania")
			return
		}
		if in.Status == "done" || in.Status == "cancelled" {
			a.engine.StopTask(r.PathValue("id"), tid) // agent nie pracuje dalej nad zamkniętym zadaniem
		}
		if in.Status == "todo" || in.Status == "done" || in.Status == "cancelled" {
			a.cleanupTaskWorktree(r.PathValue("id"), tid, in.Status != "done")
		}
		if s.Snapshot().Project.Phase == "running" {
			a.engine.Ensure(r.PathValue("id"))
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("DELETE /api/projects/{id}/tasks/{tid}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		tid, _ := strconv.Atoi(r.PathValue("tid"))
		a.engine.StopTask(r.PathValue("id"), tid)
		a.cleanupTaskWorktree(r.PathValue("id"), tid, true)
		s.Update(func(st *State) {
			var out []*Task
			for _, t := range st.Tasks {
				if t.ID != tid {
					out = append(out, t)
				}
			}
			st.Tasks = out
		})
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	// "pomiń na razie" – odkłada zadanie (przerywa bieżący etap, postęp zostaje) albo je przywraca
	mux.HandleFunc("POST /api/projects/{id}/tasks/{tid}/hold", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		pid := r.PathValue("id")
		tid, _ := strconv.Atoi(r.PathValue("tid"))
		var in struct{ Held bool }
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		found := false
		s.Update(func(st *State) {
			t := st.Task(tid)
			if t == nil {
				return
			}
			found = true
			if t.Held == in.Held {
				return
			}
			t.Held = in.Held
			t.UpdatedAt = time.Now()
			if in.Held {
				t.Comments = append(t.Comments, Comment{Author: "user", Text: "⏭ Zadanie odłożone (pominięte na razie).", Time: time.Now()})
				st.AddMessage("system", fmt.Sprintf("⏭ Zadanie #%d „%s” odłożone – agenci go nie biorą, dopóki go nie przywrócisz. Postęp zostaje.", tid, t.Title), tid, "")
			} else {
				t.Comments = append(t.Comments, Comment{Author: "user", Text: "↩ Zadanie przywrócone do realizacji.", Time: time.Now()})
				st.AddMessage("system", fmt.Sprintf("↩ Zadanie #%d „%s” przywrócone do realizacji.", tid, t.Title), tid, "")
			}
		})
		if !found {
			fail(w, 404, "brak zadania")
			return
		}
		if in.Held {
			a.engine.StopTask(pid, tid)
		}
		if s.Snapshot().Project.Phase == "running" {
			a.engine.Ensure(pid)
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("POST /api/projects/{id}/tasks/{tid}/answer", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		tid, _ := strconv.Atoi(r.PathValue("tid"))
		var in struct{ Text string }
		if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.Text) == "" {
			fail(w, 400, "pusta odpowiedź")
			return
		}
		s.Update(func(st *State) {
			if t := st.Task(tid); t != nil {
				unblock(t, "user", in.Text)
				st.AddMessage("user", fmt.Sprintf("Odpowiedź do zadania #%d: %s", tid, in.Text), tid, "")
			}
		})
		if s.Snapshot().Project.Phase == "running" {
			a.engine.Ensure(r.PathValue("id"))
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("POST /api/projects/{id}/tasks/{tid}/comment", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		tid, _ := strconv.Atoi(r.PathValue("tid"))
		var in struct{ Text string }
		if err := readJSON(r, &in); err != nil || strings.TrimSpace(in.Text) == "" {
			fail(w, 400, "pusty komentarz")
			return
		}
		s.Update(func(st *State) {
			if t := st.Task(tid); t != nil {
				t.Comments = append(t.Comments, Comment{Author: "user", Text: in.Text, Time: time.Now()})
			}
		})
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	// logi uruchomień
	mux.HandleFunc("GET /api/projects/{id}/runs/{rid}/log", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		rid := r.PathValue("rid")
		if strings.ContainsAny(rid, `/\.`) {
			fail(w, 400, "zły identyfikator")
			return
		}
		b, err := os.ReadFile(a.runLogPath(r.PathValue("id"), rid))
		events := []LogEvent{}
		if err == nil {
			for _, line := range strings.Split(string(b), "\n") {
				var ev LogEvent
				if json.Unmarshal([]byte(line), &ev) == nil {
					events = append(events, ev)
				}
			}
		}
		writeJSON(w, 200, events)
	}))

	// pamięć / dokumenty projektu
	mux.HandleFunc("GET /api/projects/{id}/files/{name}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		rel, ok := memoryFiles[r.PathValue("name")]
		if !ok {
			fail(w, 404, "nieznany plik")
			return
		}
		b, _ := os.ReadFile(filepath.Join(a.workspace(s.Snapshot()), rel))
		writeJSON(w, 200, map[string]string{"path": rel, "content": string(b)})
	}))

	mux.HandleFunc("PUT /api/projects/{id}/files/{name}", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		rel, ok := memoryFiles[r.PathValue("name")]
		if !ok {
			fail(w, 404, "nieznany plik")
			return
		}
		var in struct{ Content string }
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		p := filepath.Join(a.workspace(s.Snapshot()), rel)
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(in.Content), 0o644); err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))

	mux.HandleFunc("GET /api/projects/{id}/git", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		out, _ := gitRun(a.workspace(s.Snapshot()), "log", "--oneline", "-n", "50")
		writeJSON(w, 200, map[string]string{"log": out, "path": a.workspace(s.Snapshot())})
	}))

	// limity subskrypcji
	mux.HandleFunc("GET /api/usage", func(w http.ResponseWriter, r *http.Request) {
		cfg := a.config()
		writeJSON(w, 200, map[string]any{"usage": a.Usage(), "stopPercent": cfg.UsageStopPercent, "alerts": cfg.UsageAlerts,
			"autoCompact": cfg.AutoCompactCache, "cacheTtlSec": int(cacheTTL.Seconds()), "compactLeadSec": int(cacheCompactLead.Seconds()), "compactMinContext": cacheCompactMinContext})
	})
	mux.HandleFunc("POST /api/usage/refresh", func(w http.ResponseWriter, r *http.Request) {
		go a.RefreshUsage()
		writeJSON(w, 202, map[string]string{"ok": "1"})
	})

	// konfiguracja i prompty ról
	mux.HandleFunc("GET /api/config", func(w http.ResponseWriter, r *http.Request) {
		prompts := map[string]string{}
		for _, role := range roleNames {
			b, _ := os.ReadFile(a.promptPath(role))
			prompts[role] = string(b)
		}
		std, _ := os.ReadFile(a.standardsPath())
		prompts[standardsKey] = string(std)
		writeJSON(w, 200, map[string]any{"config": a.config(), "prompts": prompts, "roles": roleNames, "modernStandby": modernStandby(), "sleepAfterSec": int(sleepTimeout().Seconds()), "wake": a.wake.status()})
	})

	// budzik po limicie: stan i test ("obudź za N minut") – wake.go
	mux.HandleFunc("GET /api/power/wake", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, a.wake.status())
	})
	mux.HandleFunc("POST /api/power/wake-test", func(w http.ResponseWriter, r *http.Request) {
		if !wakeSupported() {
			fail(w, 400, "budzik działa tylko na Windows")
			return
		}
		a.wake.set(wakeTestKey, time.Now().Add(3*time.Minute))
		writeJSON(w, 200, a.wake.status())
	})

	mux.HandleFunc("PUT /api/config", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Config  Config            `json:"config"`
			Prompts map[string]string `json:"prompts"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		if in.Config.MaxAttempts < 1 {
			in.Config.MaxAttempts = 3
		}
		in.Config.PermissionMode = normalizePermissionMode(in.Config.PermissionMode)
		if in.Config.Roles == nil {
			in.Config.Roles = defaultConfig().Roles
		}
		alerts := []UsageAlert{}
		for _, al := range in.Config.UsageAlerts {
			if al.Percent > 0 && al.Percent <= 100 {
				alerts = append(alerts, al)
			}
		}
		sort.Slice(alerts, func(i, j int) bool { return alerts[i].Percent < alerts[j].Percent })
		in.Config.UsageAlerts = alerts
		a.cfgMu.Lock()
		a.cfg = in.Config
		err := a.saveConfig()
		a.cfgMu.Unlock()
		a.hub.Pub("usage", a.Usage()) // widget limitów przeładuje progi powiadomień
		for role, text := range in.Prompts {
			if role == standardsKey {
				// pusty standard = wyłączony (świadomy wybór użytkownika)
				_ = os.WriteFile(a.standardsPath(), []byte(text), 0o644)
			} else if _, ok := defaultPrompts[role]; ok && strings.TrimSpace(text) != "" {
				_ = os.WriteFile(a.promptPath(role), []byte(text), 0o644)
			}
		}
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		writeJSON(w, 200, map[string]string{"ok": "1"})
	})

	mux.HandleFunc("POST /api/config/reset-prompt/{role}", func(w http.ResponseWriter, r *http.Request) {
		role := r.PathValue("role")
		if role == standardsKey {
			_ = os.WriteFile(a.standardsPath(), []byte(defaultStandards), 0o644)
			writeJSON(w, 200, map[string]string{"prompt": defaultStandards})
			return
		}
		def, ok := defaultPrompts[role]
		if !ok {
			fail(w, 404, "nieznana rola")
			return
		}
		_ = os.WriteFile(a.promptPath(role), []byte(def), 0o644)
		writeJSON(w, 200, map[string]string{"prompt": def})
	})
}

const maxParallelLimit = 6

func taskInFlight(st *State, tid int) bool {
	for _, w := range st.Project.Workers {
		if w.TaskID == tid {
			return true
		}
	}
	return false
}

// cleanupTaskWorktree – usuwa worktree zadania zamkniętego/zresetowanego/usuniętego ręcznie (o ile agent właśnie w nim nie pracuje).
func (a *App) cleanupTaskWorktree(pid string, tid int, force bool) {
	st := a.store(pid).Snapshot()
	t := st.Task(tid)
	if t == nil || (t.Worktree == "" && t.Branch == "") || taskInFlight(&st, tid) {
		return
	}
	if kept := a.dropWorktree(pid, tid, t.Worktree, t.Branch, force); kept {
		a.store(pid).Update(func(st *State) {
			st.AddMessage("system", fmt.Sprintf("⚠ Gałąź %s zadania #%d ma niescalone zmiany – zostawiłem ją do ręcznego scalenia.", t.Branch, tid), tid, "")
		})
	}
}

func (a *App) withProject(h func(http.ResponseWriter, *http.Request, *ProjectStore)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s := a.store(r.PathValue("id"))
		if s == nil {
			fail(w, 404, "brak projektu")
			return
		}
		h(w, r, s)
	}
}

func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
	fl, ok := w.(http.Flusher)
	if !ok {
		fail(w, 500, "brak wsparcia SSE")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := a.hub.Sub()
	defer a.hub.Unsub(ch)
	_, _ = w.Write([]byte(": ok\n\n"))
	fl.Flush()
	tick := time.NewTicker(20 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			_, _ = w.Write(msg)
			fl.Flush()
		case <-tick.C:
			_, _ = w.Write([]byte(": ping\n\n"))
			fl.Flush()
		}
	}
}
