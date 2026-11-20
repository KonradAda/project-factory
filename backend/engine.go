package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Engine – pętla realizacji zadań; jedna gorutyna-planista na projekt, która uruchamia do
// Project.MaxParallel etapów zadań naraz (każdy etap w osobnej gorutynie).
type Engine struct {
	app     *App
	baseCtx context.Context
	mu      sync.Mutex
	running map[string]context.CancelFunc
	wake    map[string]chan struct{}
	tasks   map[string]context.CancelFunc // "pid/taskID" -> anulowanie bieżącego etapu zadania
	// stopping – pętla anulowana, ale jeszcze czeka na koniec etapów w toku; restart – w tym czasie
	// przyszło Ensure (np. „Kontynuuj” zaraz po „Wstrzymaj teraz”), więc po jej końcu startuje nowa pętla
	stopping map[string]bool
	restart  map[string]bool
}

// limitWaitLabel – początek napisu w Project.Busy na czas czekania na odnowienie limitu.
const limitWaitLabel = "Limit użycia – czekam do "

func NewEngine(a *App) *Engine {
	return &Engine{app: a, baseCtx: context.Background(), running: map[string]context.CancelFunc{}, wake: map[string]chan struct{}{},
		tasks: map[string]context.CancelFunc{}, stopping: map[string]bool{}, restart: map[string]bool{}}
}

// Ensure uruchamia pętlę projektu; gdy już działa – budzi ją (nowe/odblokowane zadanie, zmiana liczby agentów).
func (e *Engine) Ensure(pid string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if _, ok := e.running[pid]; ok {
		if e.stopping[pid] { // stara pętla się zamyka – nie wolno tylko jej „budzić”, bo nikt nie podejmie pracy
			e.restart[pid] = true
			return
		}
		select {
		case e.wake[pid] <- struct{}{}:
		default:
		}
		return
	}
	ctx, cancel := context.WithCancel(e.baseCtx)
	wake := make(chan struct{}, 1)
	e.running[pid], e.wake[pid] = cancel, wake
	go func() {
		defer func() {
			e.mu.Lock()
			delete(e.running, pid)
			delete(e.wake, pid)
			delete(e.stopping, pid)
			again := e.restart[pid]
			delete(e.restart, pid)
			e.mu.Unlock()
			// pętlę zatrzymano, ale projekt nadal ma fazę "running" (np. wstrzymanie i wznowienie tuż po sobie):
			// bez restartu zadania wisiałyby jako „zatrzymane” przy przyciskach „Wstrzymaj”
			if !again && ctx.Err() != nil {
				if s := e.app.store(pid); s != nil && s.Snapshot().Project.Phase == "running" {
					again = true
				}
			}
			if again {
				e.Ensure(pid) // nowa pętla sama sprawdzi, czy faza to nadal "running"
			}
		}()
		e.loop(ctx, pid, wake)
	}()
}

func (e *Engine) Stop(pid string) {
	e.mu.Lock()
	cancel, ok := e.running[pid]
	if ok {
		e.stopping[pid] = true
		delete(e.restart, pid) // późniejsze Ensure ustawi go ponownie
	}
	e.mu.Unlock()
	if ok {
		cancel()
	}
}

func taskKey(pid string, tid int) string { return fmt.Sprintf("%s/%d", pid, tid) }

// StopTask przerywa bieżący etap zadania (jeśli trwa); zwraca true, gdy agent pracował.
func (e *Engine) StopTask(pid string, tid int) bool {
	e.mu.Lock()
	cancel, ok := e.tasks[taskKey(pid, tid)]
	e.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

func (e *Engine) IsRunning(pid string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	_, ok := e.running[pid]
	return ok
}

func (e *Engine) loop(ctx context.Context, pid string, wake <-chan struct{}) {
	a := e.app
	s := a.store(pid)
	inflight := map[int]bool{} // zadania, których etap właśnie trwa
	done := make(chan int)
	// pętla kończy się dopiero, gdy wszystkie uruchomione etapy się zakończą (stan musi być spójny)
	defer func() {
		for len(inflight) > 0 {
			delete(inflight, <-done)
		}
	}()
	// wait – czeka na koniec któregoś etapu, wybudzenie albo anulowanie; false = koniec pętli
	wait := func() bool {
		select {
		case <-ctx.Done():
			return false
		case id := <-done:
			delete(inflight, id)
		case <-wake:
		}
		return true
	}
	for {
		if ctx.Err() != nil {
			return
		}
		st := s.Snapshot()
		if st.Project.Phase != "running" {
			return
		}
		// pauza na limit – najpierw dokończ etapy w toku, potem czekaj
		if until := st.Project.PausedUntil; until > 0 {
			if len(inflight) > 0 {
				if !wait() {
					return
				}
				continue
			}
			if time.Now().Unix() < until {
				s.Update(func(st *State) {
					st.Project.Busy = limitWaitLabel + time.Unix(until, 0).Format("15:04")
				})
				// sprawdzanie zegara ściennego co 30 s: timery nie liczą czasu uśpienia komputera,
				// więc po wybudzeniu praca rusza od razu, jeśli limit już się odnowił
				if a.config().WakeAfterLimit {
					a.wake.set(pid, time.Unix(until, 0).Add(wakeAfterReset))
				}
				tick := time.NewTicker(30 * time.Second)
				for time.Now().Unix() < until {
					select {
					case <-ctx.Done():
						tick.Stop()
						a.wake.clear(pid)
						return
					case <-tick.C:
					case <-a.wake.firedChan(): // wybudzenie budzikiem – sprawdź zegar od razu
					}
				}
				tick.Stop()
				a.wake.clear(pid)
			}
			s.Update(func(st *State) {
				// czekanie mogło zostać przerwane ręcznym wznowieniem – wtedy nie ma czego ogłaszać
				if st.Project.PausedUntil != 0 {
					st.AddMessage("system", "▶ Limit odnowiony – wznawiam pracę.", 0, "")
				}
				st.Project.PausedUntil, st.Project.PauseReason = 0, ""
				if strings.HasPrefix(st.Project.Busy, limitWaitLabel) {
					st.Project.Busy = ""
				}
			})
			a.wake.poke() // praca rusza – blokada usypiania ma się włączyć od razu
			continue
		}

		// próg zużycia limitu 5h z ustawień
		if blocked, used, resetAt := a.usageBlock(); blocked {
			until := resetAt + 60
			s.Update(func(st *State) {
				st.Project.PausedUntil = until
				st.Project.PauseReason = fmt.Sprintf("Zużycie limitu 5h: %.0f%% (próg %.0f%%). Automatyczne wznowienie po odnowieniu ok. %s.",
					used, a.config().UsageStopPercent, time.Unix(until, 0).Format("15:04"))
				st.AddMessage("system", "⏳ "+st.Project.PauseReason, 0, "")
			})
			continue
		}

		e.sweepWorktrees(pid, inflight)
		st = s.Snapshot()

		cands := candidates(&st, inflight)
		// "wstrzymaj po zadaniu" – dokańczamy tylko zadania z listy, nowych nie zaczynamy
		if st.Project.PauseRequested {
			var allowed []*Task
			for _, t := range cands {
				if containsInt(st.Project.PauseAfterTasks, t.ID) {
					allowed = append(allowed, t)
				}
			}
			if len(allowed) == 0 && len(inflight) == 0 {
				pause := len(cands) > 0
				s.Update(func(st *State) {
					st.Project.PauseRequested, st.Project.PauseAfterTasks = false, nil
					if pause {
						st.Project.Phase = "paused"
						st.Project.PauseReason = "Wstrzymane po zakończeniu zadania (na Twoje żądanie). Kliknij „Kontynuuj”, aby ruszyć dalej."
						st.AddMessage("system", "⏸ Bieżące zadania zakończone – wstrzymuję realizację zgodnie z prośbą.", 0, "")
					}
				})
				if pause {
					return
				}
			} else {
				cands = allowed
			}
		}

		n := st.Project.parallel()
		picks := pickTasks(&st, cands, inflight, n)
		if len(picks) == 0 && len(inflight) == 0 {
			if !hasWorkNow(&st, time.Now()) { // zostały najwyżej zadania czekające na termin
				if !st.Project.PortabilityCheck {
					// raz na projekt, przed podsumowaniem: sprawdzenie, czy projekt da się postawić od zera z repozytorium
					s.Update(func(st *State) {
						st.Project.PortabilityCheck = true
						t := st.NewTask(portabilityTaskTitle, portabilityTaskDesc, portabilityTaskAcceptance, "developer", nil)
						st.AddMessage("system", fmt.Sprintf("📦 Wszystkie zadania zakończone – dodaję zadanie #%d „%s” przed podsumowaniem.", t.ID, t.Title), t.ID, "")
					})
					continue
				}
				if !hasOpenTasks(&st) || doneSinceWrapup(&st) {
					e.wrapup(pid)
				}
				s.Update(func(st *State) {
					if note := scheduledNote(st, time.Now()); note != "" {
						st.Project.Phase = "done" // zegar (schedule.go) wznowi projekt w terminie
						st.AddMessage("system", note, 0, "")
					}
				})
				return
			}
			s.Update(func(st *State) {
				if !st.Project.Waiting {
					st.Project.Waiting = true
					if hasBlockedTasks(st) {
						st.AddMessage("system", "⏸ Brak zadań do wykonania – czekam na Twoje odpowiedzi w zablokowanych zadaniach (tablica lub czat).", 0, "")
					} else {
						st.AddMessage("system", "⏸ Zostały tylko zadania odłożone (pominięte na razie) albo od nich zależne – przywróć je na tablicy, gdy mają być realizowane.", 0, "")
					}
				}
			})
			return
		}
		if len(picks) > 0 {
			s.Update(func(st *State) {
				st.Project.Waiting = false
				for _, p := range picks {
					if tt := st.Task(p.ID); tt != nil && tt.Mode == "" {
						tt.Mode = modeWorktree
						if n == 1 {
							tt.Mode = modeInPlace
						}
					}
				}
			})
		}
		for _, t := range picks {
			inflight[t.ID] = true
			tctx, tcancel := context.WithCancel(ctx)
			e.mu.Lock()
			e.tasks[taskKey(pid, t.ID)] = tcancel
			e.mu.Unlock()
			go func(id int) {
				defer func() {
					e.mu.Lock()
					delete(e.tasks, taskKey(pid, id))
					e.mu.Unlock()
					tcancel()
					done <- id
				}()
				if err := e.runStage(tctx, pid, id); err != nil && !errors.Is(err, context.Canceled) {
					s.Update(func(st *State) { st.AddMessage("system", "Błąd silnika: "+err.Error(), id, "") })
					select {
					case <-ctx.Done():
					case <-time.After(3 * time.Second):
					}
				}
			}(t.ID)
		}
		if !wait() {
			return
		}
	}
}

// candidates – zadania gotowe do realizacji (zależności spełnione, nie w toku), najpierw już rozpoczęte.
func candidates(st *State, inflight map[int]bool) []*Task {
	now := time.Now().Unix()
	done := map[int]bool{}
	for _, t := range st.Tasks {
		if t.Status == "done" || t.Status == "cancelled" {
			done[t.ID] = true
		}
	}
	var started, fresh []*Task
	for _, t := range st.Tasks {
		if done[t.ID] || t.Status == "blocked" || t.Held || inflight[t.ID] || t.NotBefore > now {
			continue
		}
		ok := true
		for _, d := range t.DependsOn {
			if !done[d] && st.Task(d) != nil {
				ok = false
			}
		}
		if !ok {
			continue
		}
		if t.Stage > 0 || t.Attempts > 0 || t.Mode != "" {
			started = append(started, t)
		} else {
			fresh = append(fresh, t)
		}
	}
	return append(started, fresh...)
}

// pickTasks – wybiera zadania na wolne sloty. Zadanie pracujące w katalogu projektu (inplace) zawsze idzie samo:
// czeka, aż skończą się inne etapy, a w czasie jego pracy nic innego nie startuje (nie blokujemy go nowymi zadaniami).
func pickTasks(st *State, cands []*Task, inflight map[int]bool, n int) []*Task {
	for id := range inflight {
		if t := st.Task(id); t != nil && t.Mode == modeInPlace {
			return nil
		}
	}
	free := n - len(inflight)
	var out []*Task
	for _, t := range cands {
		if free <= 0 {
			break
		}
		if t.Mode == modeInPlace || (t.Mode == "" && n == 1) {
			if len(inflight) == 0 && len(out) == 0 {
				out = append(out, t)
			}
			break
		}
		out = append(out, t)
		free--
	}
	return out
}

func nextTask(st *State) *Task {
	if c := candidates(st, nil); len(c) > 0 {
		return c[0]
	}
	return nil
}

// sweepWorktrees – sprząta worktree zadań zamkniętych poza normalnym scalaniem (anulowane, ręcznie oznaczone jako gotowe).
func (e *Engine) sweepWorktrees(pid string, inflight map[int]bool) {
	a := e.app
	s := a.store(pid)
	for _, t := range s.Snapshot().Tasks {
		if inflight[t.ID] || t.Worktree == "" || (t.Status != "done" && t.Status != "cancelled") {
			continue
		}
		if kept := a.dropWorktree(pid, t.ID, t.Worktree, t.Branch, t.Status == "cancelled"); kept {
			id, branch := t.ID, t.Branch
			s.Update(func(st *State) {
				st.AddMessage("system", fmt.Sprintf("⚠ Zadanie #%d oznaczono jako gotowe, ale jego gałąź %s ma niescalone zmiany – zostawiłem ją do ręcznego scalenia.", id, branch), id, "")
			})
		}
	}
}

func containsInt(xs []int, x int) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

type verdict struct {
	Status   string    `json:"status"`
	Summary  string    `json:"summary"`
	Feedback string    `json:"feedback"`
	Question string    `json:"question"`
	Findings []finding `json:"findings"`
	Lesson   string    `json:"lesson"` // reviewer/tester przy odrzuceniu: ogólna zasada, żeby błąd nie wracał
}

type finding struct {
	Severity string `json:"severity"` // blocker | major | minor
	File     string `json:"file"`
	Problem  string `json:"problem"`
	Fix      string `json:"fix"`
}

func (f finding) String() string {
	s := "[" + f.Severity + "] "
	if f.File != "" {
		s += f.File + ": "
	}
	s += f.Problem
	if f.Fix != "" {
		s += " → " + f.Fix
	}
	return s
}

// normalize – uwagi blocker/major zawsze oznaczają odrzucenie (niezależnie od statusu zwróconego przez agenta);
// zwraca uwagi drobne (minor), które nie blokują zadania.
func (v *verdict) normalize() (minor []finding) {
	var serious []string
	for _, f := range v.Findings {
		if f.Severity == "blocker" || f.Severity == "major" {
			serious = append(serious, f.String())
		} else {
			minor = append(minor, f)
		}
	}
	if len(serious) > 0 && v.Status == "pass" {
		v.Status = "fail"
	}
	if v.Status == "fail" && len(serious) > 0 {
		fb := "Do poprawy:\n"
		for i, s := range serious {
			fb += fmt.Sprintf("%d. %s\n", i+1, s)
		}
		if strings.TrimSpace(v.Feedback) != "" {
			fb += "\n" + v.Feedback
		}
		v.Feedback = fb
	}
	return minor
}

func (e *Engine) effectivePipeline(t *Task) []string {
	cfg := e.app.config()
	var out []string
	for i, r := range t.Pipeline {
		if i > 0 && ((r == "reviewer" && !cfg.ReviewerEnabled) || (r == "tester" && !cfg.TesterEnabled)) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func (e *Engine) runStage(ctx context.Context, pid string, taskID int) error {
	a := e.app
	s := a.store(pid)
	st := s.Snapshot()
	t := st.Task(taskID)
	// zastosuj ustawienia pominięcia etapów
	if pl := e.effectivePipeline(t); len(pl) != len(t.Pipeline) && t.Stage == 0 && t.Attempts == 0 {
		s.Update(func(st *State) { st.Task(taskID).Pipeline = pl })
		t.Pipeline = pl
	}
	if t.Stage >= len(t.Pipeline) {
		s.Update(func(st *State) { st.Task(taskID).Status = "done" })
		return nil
	}
	role := t.Pipeline[t.Stage]
	rc := a.roleCfg(role)
	runID := newID()
	session := newUUID()
	ws := a.workspace(st)
	dir := ws
	prompt := stagePrompt(st, t, role)
	if role == "developer" {
		prompt += lessonsSection(ws)
	}
	var fullPrompt string // pełne polecenie – zapas, gdy wznowienie sesji się nie uda
	if t.Mode == modeWorktree {
		wt, werr := a.ensureWorktree(pid, taskID)
		if werr != nil {
			s.Update(func(st *State) {
				tt := st.Task(taskID)
				tt.Status, tt.Question = "blocked", "Nie udało się przygotować osobnego katalogu (git worktree) dla zadania: "+werr.Error()+". Sprawdź repozytorium projektu i odpowiedz, gdy będzie można ponowić."
				st.AddMessage("system", fmt.Sprintf("❓ Zadanie #%d: %s", taskID, tt.Question), taskID, "")
			})
			return nil
		}
		dir = wt
		st = s.Snapshot()
		t = st.Task(taskID)
		prompt += worktreeNote(t, currentBranch(ws))
	}
	fullPrompt = prompt
	// kolejna próba: wznowienie poprzedniej sesji tej roli z samymi nowymi wpisami historii
	resume, prevCost := false, 0.0
	startComments := len(t.Comments)
	if prev, ok := t.Sessions[role]; ok && canResumeStage(role, t, prev) && claudeSessionExists(dir, prev.ID) {
		session, resume, prevCost = prev.ID, true, prev.Cost
		prompt = followupPrompt(t, role, prev.Comments)
	}

	s.Update(func(st *State) {
		tt := st.Task(taskID)
		tt.Status, tt.Paused = activeStatus(role), false
		tt.Runs = append(tt.Runs, runID)
		tt.UpdatedAt = time.Now()
		st.Runs = append(st.Runs, &Run{ID: runID, Kind: "task", TaskID: taskID, Role: role, Model: rc.Model, SessionID: session, Status: "running", StartedAt: time.Now()})
		st.Project.Workers = append(st.Project.Workers, Worker{TaskID: taskID, RunID: runID, Role: role,
			Text: fmt.Sprintf("%s pracuje nad #%d %s", roleLabel(role), taskID, t.Title)})
	})

	req := ClaudeRequest{
		Dir: dir, Model: rc.Model, Effort: rc.Effort, SystemPromptFile: a.systemPromptFile(role), Tools: rc.Tools,
		Prompt: prompt, SessionID: session, Resume: resume, Schema: verdictSchema, OnEvent: a.logger(pid, runID),
	}
	res, err := a.runClaude(ctx, req)
	if resume && ctx.Err() == nil && (err != nil || (res != nil && res.IsError && !res.RateLimited)) {
		// wznowienie się nie udało (np. brak pliku sesji) – próba od zera z pełnym poleceniem
		a.logger(pid, runID)(LogEvent{T: time.Now(), Kind: "info", Text: "wznowienie sesji nieudane – start od zera"})
		req.Resume, req.SessionID, req.Prompt = false, newUUID(), fullPrompt
		res, err = a.runClaude(ctx, req)
	}

	finishRun := func(st *State, status, summary string) {
		r := st.Run(runID)
		now := time.Now()
		r.EndedAt, r.Status, r.Summary = &now, status, summary
		if res != nil {
			cost := res.CostUSD
			if resume && res.SessionID == session && cost >= prevCost {
				cost -= prevCost // CLI podaje koszt łączny wznowionej sesji – liczymy tylko ten przebieg
			}
			r.CostUSD = cost
			st.Project.CostUSD += cost
			r.Context = res.ContextTokens
			if res.Tokens.total() > 0 {
				tk := res.Tokens
				r.Tokens = &tk
			}
			if status == "ok" && res.SessionID != "" && resumableRole(role) {
				if tt := st.Task(taskID); tt != nil {
					if tt.Sessions == nil {
						tt.Sessions = map[string]StageSession{}
					}
					tt.Sessions[role] = StageSession{ID: res.SessionID, Context: res.ContextTokens, Comments: startComments, Cost: res.CostUSD}
				}
			}
		}
		workers := st.Project.Workers[:0]
		for _, w := range st.Project.Workers {
			if w.RunID != runID {
				workers = append(workers, w)
			}
		}
		st.Project.Workers = workers
	}

	// przerwane (pauza)
	if ctx.Err() != nil {
		s.Update(func(st *State) {
			finishRun(st, "cancelled", "przerwane")
			tt := st.Task(taskID)
			if tt == nil || tt.Status == "done" || tt.Status == "cancelled" { // usunięte / zamknięte ręcznie w trakcie
				return
			}
			tt.Comments = append(tt.Comments, Comment{Author: "system", Text: interruptedNote(role), Time: time.Now()})
			tt.Status, tt.Paused = activeStatus(role), true // zostaje w kolumnie etapu, oznaczone jako zatrzymane
		})
		return ctx.Err()
	}
	// limit
	if res != nil && res.RateLimited {
		until := res.ResetsAt
		if until <= time.Now().Unix() {
			until = time.Now().Add(15 * time.Minute).Unix()
		}
		until += 60
		s.Update(func(st *State) {
			finishRun(st, "rate_limited", "limit użycia")
			tt := st.Task(taskID)
			tt.Status = idleStatus(tt)
			st.Project.PausedUntil = until
			st.Project.PauseReason = "Osiągnięto limit użycia Claude. Automatyczne wznowienie ok. " + time.Unix(until, 0).Format("15:04") + "."
			st.AddMessage("system", "⏳ "+st.Project.PauseReason, taskID, runID)
		})
		return nil
	}

	var v verdict
	if err == nil {
		raw := res.Structured
		if len(raw) == 0 {
			raw = json.RawMessage(extractJSON(res.Text))
		}
		if jerr := json.Unmarshal(raw, &v); jerr != nil || v.Status == "" {
			if res.IsError {
				err = fmt.Errorf("agent zakończył się błędem: %s", trunc(res.Text, 500))
			} else {
				err = fmt.Errorf("brak poprawnego werdyktu od agenta")
			}
		}
	}
	if err != nil {
		v = verdict{Status: "fail", Summary: "Błąd techniczny uruchomienia agenta", Feedback: err.Error()}
		// błąd techniczny traktujemy jak nieudaną próbę tego samego etapu
		s.Update(func(st *State) {
			finishRun(st, "error", trunc(err.Error(), 300))
			tt := st.Task(taskID)
			tt.Attempts++
			tt.Comments = append(tt.Comments, Comment{Author: "system", Text: "Błąd techniczny: " + trunc(err.Error(), 800), Time: time.Now()})
			tt.Status = idleStatus(tt)
		})
		return e.maybeEscalate(ctx, pid, taskID)
	}

	minor := v.normalize()
	if len(minor) > 0 {
		var lines []string
		for _, f := range minor {
			lines = append(lines, "- "+oneLine(f.String()))
		}
		mu := a.gitLock(pid)
		mu.Lock()
		appendReviewNotes(ws, fmt.Sprintf("#%d %s (%s)", t.ID, t.Title, roleLabel(role)), lines)
		mu.Unlock()
	}
	if (role == "reviewer" || role == "tester") && v.Status == "fail" && strings.TrimSpace(v.Lesson) != "" {
		mu := a.gitLock(pid)
		mu.Lock()
		appendLesson(ws, v.Lesson, t.ID)
		mu.Unlock()
	}

	if t.Mode == modeWorktree {
		// rozwiązywanie konfliktu scalania: znaczniki w plikach = etap nieudany, scalanie zostaje otwarte
		markers := len(t.Conflicts) > 0 && hasConflictMarkers(dir, t.Conflicts)
		if markers && v.Status == "pass" {
			v.Status = "fail"
			v.Summary = "W plikach nadal są znaczniki konfliktu scalania. " + v.Summary
			v.Feedback = "Rozwiąż konflikty (usuń znaczniki <<<<<<< ======= >>>>>>>) w plikach: " + strings.Join(t.Conflicts, ", ") + "\n\n" + v.Feedback
		}
		if !markers {
			// commit po etapie – kolejne etapy widzą zmiany zadania w `git diff <główna>...HEAD`; kończy też scalanie po konflikcie
			a.reportSkipped(pid, gitCommit(dir, fmt.Sprintf("#%d %s – %s", t.ID, t.Title, roleLabel(role))))
			if len(t.Conflicts) > 0 {
				s.Update(func(st *State) { st.Task(taskID).Conflicts = nil })
				t.Conflicts = nil
			}
		}
	}

	switch v.Status {
	case "pass":
		// ostatni etap w worktree – scalenie z główną gałęzią (konflikt = powrót do developera)
		if t.Stage+1 >= len(t.Pipeline) && t.Mode == modeWorktree {
			conflicts, merr := a.mergeTask(pid, taskID)
			if merr != nil {
				s.Update(func(st *State) {
					finishRun(st, "ok", v.Summary)
					tt := st.Task(taskID)
					tt.Comments = append(tt.Comments, Comment{Author: role, Text: "✅ " + v.Summary, Time: time.Now(), RunID: runID})
					tt.Status, tt.Question = "blocked", fmt.Sprintf("Zadanie przeszło wszystkie etapy, ale scalenie gałęzi %s nie powiodło się: %s. Napraw repozytorium (%s) i odpowiedz, żeby ponowić.", t.Branch, merr.Error(), e.app.workspace(*st))
					tt.Stage = len(tt.Pipeline) - 1
					st.AddMessage("system", fmt.Sprintf("❓ Zadanie #%d „%s”: %s", taskID, tt.Title, tt.Question), taskID, runID)
				})
				return nil
			}
			if len(conflicts) > 0 {
				s.Update(func(st *State) {
					finishRun(st, "ok", v.Summary)
					tt := st.Task(taskID)
					tt.Comments = append(tt.Comments, Comment{Author: role, Text: "✅ " + v.Summary, Time: time.Now(), RunID: runID},
						Comment{Author: "system", Text: "⚠ Konflikt przy scalaniu z główną gałęzią (w międzyczasie scalono inne zadania). Pliki:\n- " +
							strings.Join(conflicts, "\n- ") + "\n\nZadanie wraca do pierwszego etapu – trzeba rozwiązać konflikty.", Time: time.Now()})
					tt.Conflicts = conflicts
					tt.Stage = 0
					tt.Status = idleStatus(tt)
					tt.UpdatedAt = time.Now()
					st.AddMessage("system", fmt.Sprintf("⚠ Zadanie #%d „%s”: konflikt scalania (%s) – wraca do developera.", taskID, tt.Title, strings.Join(conflicts, ", ")), taskID, runID)
				})
				return nil
			}
			s.Update(func(st *State) {
				tt := st.Task(taskID)
				tt.Worktree, tt.Branch = "", ""
			})
		}
		finished := false
		s.Update(func(st *State) {
			finishRun(st, "ok", v.Summary)
			tt := st.Task(taskID)
			text := "✅ " + v.Summary
			if len(minor) > 0 {
				text += "\n\nUwagi drobne (zapisane w docs/REVIEW_NOTES.md):"
				for _, f := range minor {
					text += "\n- " + f.String()
				}
			} else if fb := strings.TrimSpace(v.Feedback); fb != "" {
				text += "\n\n" + fb
			}
			tt.Comments = append(tt.Comments, Comment{Author: role, Text: text, Time: time.Now(), RunID: runID})
			tt.Stage++
			if tt.Stage >= len(tt.Pipeline) {
				tt.Status = "done"
				finished = true
				st.AddMessage(role, fmt.Sprintf("✅ Zadanie #%d „%s” zakończone. %s", tt.ID, tt.Title, v.Summary), tt.ID, runID)
			} else {
				tt.Status = idleStatus(tt)
			}
			tt.UpdatedAt = time.Now()
		})
		if finished {
			mu := a.gitLock(pid)
			mu.Lock()
			appendProgress(ws, fmt.Sprintf("- %s · #%d %s — %s", time.Now().Format("2006-01-02 15:04"), t.ID, t.Title, oneLine(v.Summary)))
			if t.Mode == modeWorktree {
				a.reportSkipped(pid, gitCommitDocs(ws, fmt.Sprintf("Postęp: #%d %s", t.ID, t.Title))) // kod już scalony
			} else {
				a.reportSkipped(pid, gitCommit(ws, fmt.Sprintf("#%d %s", t.ID, t.Title)))
			}
			mu.Unlock()
		}
		return nil

	case "blocked":
		q := v.Question
		if q == "" {
			q = v.Summary
		}
		s.Update(func(st *State) {
			finishRun(st, "ok", "zablokowane: "+v.Summary)
			tt := st.Task(taskID)
			tt.Status, tt.Question = "blocked", q
			tt.Comments = append(tt.Comments, Comment{Author: role, Text: "❓ " + q, Time: time.Now(), RunID: runID})
			st.AddMessage(role, fmt.Sprintf("❓ Zadanie #%d „%s” wymaga Twojej decyzji:\n%s", tt.ID, tt.Title, q), tt.ID, runID)
		})
		return nil

	default: // fail
		fb := v.Feedback
		if fb == "" {
			fb = v.Summary
		}
		s.Update(func(st *State) {
			finishRun(st, "ok", "odrzucone: "+v.Summary)
			tt := st.Task(taskID)
			tt.Attempts++
			tt.Comments = append(tt.Comments, Comment{Author: role, Text: "❌ " + v.Summary + "\n\n" + fb, Time: time.Now()})
			tt.Stage = 0 // wraca do pierwszego etapu (developer/analyst/tester)
			tt.Status = idleStatus(tt)
		})
		return e.maybeEscalate(ctx, pid, taskID)
	}
}

// maybeEscalate – po zbyt wielu nieudanych próbach orkiestrator decyduje co dalej.
func (e *Engine) maybeEscalate(ctx context.Context, pid string, taskID int) error {
	a := e.app
	s := a.store(pid)
	st := s.Snapshot()
	t := st.Task(taskID)
	if t.Attempts < a.config().MaxAttempts {
		return nil
	}
	if t.Escalations >= 2 {
		s.Update(func(st *State) {
			tt := st.Task(taskID)
			tt.Status = "blocked"
			tt.Question = "Zadanie wielokrotnie nie przechodzi weryfikacji. Zobacz historię i zdecyduj: doprecyzuj wymagania, zmień podejście albo anuluj."
			st.AddMessage("system", fmt.Sprintf("❓ Zadanie #%d utknęło po wielu próbach – potrzebna Twoja decyzja.", taskID), taskID, "")
		})
		return nil
	}
	mu := a.orchLock(pid)
	mu.Lock()
	defer mu.Unlock()
	var hist strings.Builder
	for _, c := range t.Comments {
		fmt.Fprintf(&hist, "[%s] %s\n\n", c.Author, trunc(c.Text, 1500))
	}
	prompt := fmt.Sprintf(`Zadanie #%d „%s” nie przechodzi weryfikacji po %d próbach.
Opis: %s

Historia:
%s
Zdecyduj (structured output):
- "retry" – podaj w guidance konkretne wskazówki/zmienione podejście dla developera (możesz też doprecyzować wymagania w docs/SPEC.md),
- "ask_user" – gdy potrzebna decyzja użytkownika (question),
- "skip" – gdy zadanie jest zbędne lub niewykonalne (reason).`, t.ID, t.Title, t.Attempts, t.Description, hist.String())
	res, runID, err := a.orchestratorCall(pid, "escalation", prompt, escalationSchema, taskID)
	var d struct{ Action, Guidance, Question, Reason string }
	if err == nil {
		raw := res.Structured
		if len(raw) == 0 {
			raw = json.RawMessage(extractJSON(res.Text))
		}
		_ = json.Unmarshal(raw, &d)
	}
	s.Update(func(st *State) {
		tt := st.Task(taskID)
		tt.Escalations++
		switch d.Action {
		case "retry":
			tt.Attempts = 0
			tt.Stage = 0
			tt.Sessions = nil // nowe podejście = świeże sesje agentów
			tt.Comments = append(tt.Comments, Comment{Author: "orchestrator", Text: "🔁 Nowe podejście: " + d.Guidance, Time: time.Now()})
			tt.Status = idleStatus(tt)
			st.AddMessage("orchestrator", fmt.Sprintf("🔁 Zadanie #%d: ponawiam z nowymi wskazówkami. %s", taskID, d.Reason), taskID, runID)
		case "skip":
			tt.Status = "cancelled"
			tt.Comments = append(tt.Comments, Comment{Author: "orchestrator", Text: "⏭ Pominięte: " + d.Reason, Time: time.Now()})
			st.AddMessage("orchestrator", fmt.Sprintf("⏭ Zadanie #%d pominięte: %s", taskID, d.Reason), taskID, runID)
		default:
			q := d.Question
			if q == "" {
				q = "Zadanie nie przechodzi weryfikacji – potrzebna Twoja decyzja. " + d.Reason
			}
			if err != nil {
				q += " (błąd orkiestratora: " + err.Error() + ")"
			}
			tt.Status, tt.Question = "blocked", q
			st.AddMessage("orchestrator", fmt.Sprintf("❓ Zadanie #%d „%s”: %s", taskID, tt.Title, q), taskID, runID)
		}
	})
	return nil
}

func (e *Engine) wrapup(pid string) {
	a := e.app
	s := a.store(pid)
	mu := a.orchLock(pid)
	mu.Lock()
	res, runID, err := a.orchestratorCall(pid, "wrapup", wrapupInstruction+claudeMDSizeNote(a.workspace(s.Snapshot())), "", 0)
	mu.Unlock()
	ws := a.workspace(s.Snapshot())
	a.reportSkipped(pid, gitCommit(ws, "Podsumowanie etapu"))
	s.Update(func(st *State) {
		st.Project.Phase = "done"
		st.Project.LastWrapup = time.Now().Unix()
		if err != nil {
			st.AddMessage("system", "🎉 Wszystkie zadania zakończone (podsumowanie nie powiodło się: "+err.Error()+").", 0, runID)
		} else {
			text, _ := extractActions(res.Text)
			st.AddMessage("orchestrator", "🎉 "+strings.TrimSpace(text), 0, runID)
		}
	})
}

func stagePrompt(st State, t *Task, role string) string {
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Zadanie #%d: %s\n", t.ID, t.Title)
	fmt.Fprintf(&sb, "Projekt: %s. Twoja rola: %s (etap %d/%d: %s). Próba nr %d.\n\n", st.Project.Name, roleLabel(role), t.Stage+1, len(t.Pipeline), strings.Join(t.Pipeline, " → "), t.Attempts+1)
	fmt.Fprintf(&sb, "## Opis\n%s\n\n", t.Description)
	if len(t.Acceptance) > 0 {
		sb.WriteString("## Kryteria akceptacji\n")
		for _, c := range t.Acceptance {
			fmt.Fprintf(&sb, "- %s\n", c)
		}
		sb.WriteString("\n")
	}
	// Weryfikujący (reviewer/tester) nie widzą samooceny poprzednich etapów ("✅ wszystko działa"),
	// żeby nie sugerować się nią – widzą tylko odrzucenia, pytania i komentarze ludzi/orkiestratora.
	comments := t.Comments
	if role == "reviewer" || role == "tester" {
		comments = nil
		for _, c := range t.Comments {
			if !strings.HasPrefix(c.Text, "✅") {
				comments = append(comments, c)
			}
		}
	}
	if len(comments) > 0 {
		sb.WriteString("## Historia zadania (od najstarszych)\n")
		start := 0
		if len(comments) > 12 {
			start = len(comments) - 12
		}
		for _, c := range comments[start:] {
			fmt.Fprintf(&sb, "### [%s]\n%s\n\n", c.Author, trunc(c.Text, 3000))
		}
	}
	sb.WriteString("## Polecenie\n")
	switch role {
	case "developer":
		if t.Attempts > 0 {
			sb.WriteString("Popraw implementację zgodnie z ostatnimi uwagami z historii (review/testy/orkiestrator). ")
		}
		sb.WriteString("Zaimplementuj zadanie, zbuduj projekt i uruchom testy.\n")
	case "reviewer":
		sb.WriteString("Zrób krytyczne code review zmian w tym zadaniu (git status / git diff / nowe pliki). Nie zmieniaj kodu. Każdą znalezioną uwagę zwróć w findings z wagą.\n")
	case "tester":
		sb.WriteString("Zweryfikuj zadanie: napisz/uruchom testy automatyczne dla kryteriów akceptacji oraz cały zestaw testów.\n")
	case "analyst":
		sb.WriteString("Wykonaj analizę i zapisz wynik w docs/.\n")
	}
	sb.WriteString(verdictInstruction)
	return sb.String()
}

// interruptedNote – wpis do historii zadania, gdy etap został przerwany (pauza / restart serwera).
func interruptedNote(role string) string {
	if role == "developer" || role == "analyst" {
		return "⏸ Poprzednia próba tego etapu (" + roleLabel(role) + ") została przerwana w trakcie pracy. " +
			"W katalogu mogą być niezacommitowane, NIEDOKOŃCZONE zmiany z tej próby – zacznij od `git status` / `git diff`, " +
			"oceń je i dokończ pracę (albo popraw/wycofaj to, co niespójne). Nie zaczynaj od zera obok nich."
	}
	return "⏸ Poprzednia próba tego etapu (" + roleLabel(role) + ") została przerwana – wykonaj etap od początku. " +
		"Zmiany w katalogu mogą zawierać niedokończone pliki testów z przerwanej próby – sprawdź `git status`."
}

func roleLabel(r string) string {
	switch r {
	case "developer":
		return "Developer"
	case "reviewer":
		return "Code reviewer"
	case "tester":
		return "Tester"
	case "analyst":
		return "Analityk"
	case "orchestrator":
		return "Orkiestrator"
	}
	return r
}

func extractJSON(s string) string {
	i := strings.Index(s, "{")
	j := strings.LastIndex(s, "}")
	if i >= 0 && j > i {
		return s[i : j+1]
	}
	return "{}"
}

func oneLine(s string) string { return trunc(strings.Join(strings.Fields(s), " "), 300) }

func appendProgress(ws, line string) {
	p := filepath.Join(ws, "docs", "PROGRESS.md")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	_, _ = f.WriteString(line + "\n")
}

// appendReviewNotes – drobne uwagi z review/testów (nie blokują zadania) zbierane jako dług techniczny.
func appendReviewNotes(ws, header string, lines []string) {
	p := filepath.Join(ws, "docs", "REVIEW_NOTES.md")
	_ = os.MkdirAll(filepath.Dir(p), 0o755)
	isNew := false
	if _, err := os.Stat(p); err != nil {
		isNew = true
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if isNew {
		_, _ = f.WriteString("# Uwagi drobne z review i testów (dług techniczny)\nNie blokowały zadań. Orkiestrator może z nich utworzyć zadanie porządkowe.\n")
	}
	_, _ = f.WriteString(fmt.Sprintf("\n## %s · %s\n%s\n", time.Now().Format("2006-01-02 15:04"), header, strings.Join(lines, "\n")))
	f.Close()
	rotateReviewNotes(ws)
}

// doneSinceWrapup – czy od ostatniego podsumowania etapu zakończono jakieś zadanie.
func doneSinceWrapup(st *State) bool {
	for _, t := range st.Tasks {
		if t.Status == "done" && t.UpdatedAt.Unix() > st.Project.LastWrapup {
			return true
		}
	}
	return false
}
