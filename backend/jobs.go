package main

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Zadania w tle: długie operacje (rozpakowanie, pobieranie, generowanie, trening…) zlecone przez orkiestratora akcją
// run_background. Fabryka uruchamia proces, zapisuje log, a po zakończeniu SAMA budzi orkiestratora z wynikiem
// i jego planem "co dalej" – użytkownik nie musi pytać "i jak?".

const (
	maxJobsPerProject = 3
	defaultJobTimeout = 6 * time.Hour
	maxJobTimeout     = 48 * time.Hour
	jobLogTailLines   = 40
)

type BgJob struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	Command    string     `json:"command"`
	Then       string     `json:"then"`   // plan orkiestratora na po zakończeniu
	Status     string     `json:"status"` // running | done | failed | cancelled | interrupted
	ExitCode   int        `json:"exitCode"`
	PID        int        `json:"pid,omitempty"`
	TimeoutMin int        `json:"timeoutMin,omitempty"`
	StartedAt  time.Time  `json:"startedAt"`
	EndedAt    *time.Time `json:"endedAt,omitempty"`
}

func (st *State) Job(id string) *BgJob {
	for _, j := range st.Jobs {
		if j.ID == id {
			return j
		}
	}
	return nil
}

func runningJobs(st *State) int {
	n := 0
	for _, j := range st.Jobs {
		if j.Status == "running" {
			n++
		}
	}
	return n
}

func (a *App) jobLogPath(pid, jid string) string {
	return filepath.Join(a.dataDir, "projects", pid, "jobs", jid+".log")
}

type jobRegistry struct {
	mu      sync.Mutex
	cancels map[string]context.CancelFunc // jobID -> anulowanie
}

var jobs = jobRegistry{cancels: map[string]context.CancelFunc{}}

// newBackgroundJob – wywoływane z applyAction (pod blokadą stanu); proces startuje w osobnej gorutynie.
func (a *App) newBackgroundJob(st *State, act Action) string {
	cmd := strings.TrimSpace(act.Command)
	if cmd == "" {
		return "zadanie w tle bez komendy – pominięte"
	}
	if runningJobs(st) >= maxJobsPerProject {
		return fmt.Sprintf("nie uruchomiono „%s”: działa już %d zadań w tle (limit)", act.Title, maxJobsPerProject)
	}
	title := strings.TrimSpace(act.Title)
	if title == "" {
		title = trunc(cmd, 60)
	}
	j := &BgJob{ID: newID(), Title: title, Command: cmd, Then: strings.TrimSpace(act.Then), Status: "running",
		TimeoutMin: act.TimeoutMin, StartedAt: time.Now()}
	st.Jobs = append(st.Jobs, j)
	ws := a.workspace(*st)
	go a.runJob(st.Project.ID, ws, *j)
	return fmt.Sprintf("uruchomiono w tle: %s (dam znać po zakończeniu)", title)
}

func (a *App) runJob(pid, dir string, j BgJob) {
	s := a.store(pid)
	timeout := defaultJobTimeout
	if j.TimeoutMin > 0 {
		timeout = min(time.Duration(j.TimeoutMin)*time.Minute, maxJobTimeout)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	jobs.mu.Lock()
	jobs.cancels[j.ID] = cancel
	jobs.mu.Unlock()
	defer func() {
		jobs.mu.Lock()
		delete(jobs.cancels, j.ID)
		jobs.mu.Unlock()
	}()

	logPath := a.jobLogPath(pid, j.ID)
	_ = os.MkdirAll(filepath.Dir(logPath), 0o755)
	logf, err := os.Create(logPath)
	if err != nil {
		a.finishJob(pid, j.ID, "failed", -1, "nie udało się utworzyć logu: "+err.Error())
		return
	}
	fmt.Fprintf(logf, "# %s\n# katalog: %s\n# komenda: %s\n\n", j.Title, dir, j.Command)

	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-ExecutionPolicy", "Bypass", "-Command", j.Command)
	} else {
		cmd = exec.CommandContext(ctx, "bash", "-lc", j.Command)
	}
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "PYTHONIOENCODING=utf-8", "PYTHONUNBUFFERED=1")
	cmd.Stdout, cmd.Stderr = logf, logf
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			killTree(cmd.Process.Pid)
		}
		return nil
	}
	cmd.WaitDelay = 10 * time.Second
	if err := cmd.Start(); err != nil {
		logf.Close()
		a.finishJob(pid, j.ID, "failed", -1, "nie udało się uruchomić: "+err.Error())
		return
	}
	s.Update(func(st *State) {
		if jj := st.Job(j.ID); jj != nil {
			jj.PID = cmd.Process.Pid
		}
	})
	werr := cmd.Wait()
	logf.Close()

	code := 0
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	switch {
	case ctx.Err() == context.DeadlineExceeded:
		a.finishJob(pid, j.ID, "failed", code, fmt.Sprintf("przekroczono limit czasu (%s)", timeout))
	case ctx.Err() == context.Canceled:
		a.finishJob(pid, j.ID, "cancelled", code, "przerwane przez użytkownika")
	case werr != nil || code != 0:
		a.finishJob(pid, j.ID, "failed", code, "")
	default:
		a.finishJob(pid, j.ID, "done", 0, "")
	}
}

// finishJob – zapisuje wynik, informuje w czacie i budzi orkiestratora (poza przerwaniem przez użytkownika).
func (a *App) finishJob(pid, jid, status string, code int, reason string) {
	s := a.store(pid)
	if s == nil { // projekt usunięty
		return
	}
	var j BgJob
	s.Update(func(st *State) {
		jj := st.Job(jid)
		if jj == nil {
			return
		}
		now := time.Now()
		jj.Status, jj.ExitCode, jj.EndedAt = status, code, &now
		j = *jj
		icon := map[string]string{"done": "✅", "failed": "❌", "cancelled": "⏹", "interrupted": "⚠"}[status]
		msg := fmt.Sprintf("%s Zadanie w tle „%s” – %s (kod %d, %s).", icon, jj.Title, jobStatusLabel(status), code, fmtDuration(now.Sub(jj.StartedAt)))
		if reason != "" {
			msg += " " + reason
		}
		st.AddMessage("system", msg, 0, "")
	})
	if j.ID == "" || status == "cancelled" {
		return // przerwane ręcznie – użytkownik wie; orkiestrator zobaczy to w kontekście przy następnej wiadomości
	}
	tail := tailFile(a.jobLogPath(pid, jid), jobLogTailLines)
	var sb strings.Builder
	fmt.Fprintf(&sb, "[ZADANIE W TLE ZAKOŃCZONE] To automatyczna wiadomość Fabryki, nie od użytkownika.\n"+
		"Zadanie: %s\nStatus: %s, kod wyjścia %d, czas %s.", j.Title, jobStatusLabel(status), code, fmtDuration(j.EndedAt.Sub(j.StartedAt)))
	if reason != "" {
		fmt.Fprintf(&sb, " %s", reason)
	}
	fmt.Fprintf(&sb, "\nKomenda: %s\nPełny log: %s\nOstatnie linie logu:\n```\n%s\n```\n", j.Command, a.jobLogPath(pid, jid), tail)
	if j.Then != "" {
		fmt.Fprintf(&sb, "Twój plan na po zakończeniu: %s\n", j.Then)
	}
	sb.WriteString("Sprawdź wynik i kontynuuj zgodnie z planem (kolejne długie kroki znowu przez run_background). " +
		"Potem napisz użytkownikowi krótko: co zostało zrobione, wynik i co dalej (np. co ma odsłuchać/sprawdzić). " +
		"Jeśli coś się nie udało – napisz, co i dlaczego, i zaproponuj rozwiązanie.")
	jobWake(a, pid, sb.String())
}

func (a *App) cancelJob(jid string) bool {
	jobs.mu.Lock()
	cancel, ok := jobs.cancels[jid]
	jobs.mu.Unlock()
	if ok {
		cancel()
	}
	return ok
}

// recoverJobs – po restarcie Fabryki: proces, który nadal żyje, jest dalej obserwowany (bez kodu wyjścia),
// pozostałe zadania "running" oznaczane jako przerwane.
func (a *App) recoverJobs(pid string) {
	s := a.store(pid)
	var alive []BgJob
	s.Update(func(st *State) {
		for _, j := range st.Jobs {
			if j.Status != "running" {
				continue
			}
			if j.PID > 0 && processAlive(j.PID) {
				alive = append(alive, *j)
				continue
			}
			now := time.Now()
			j.Status, j.EndedAt, j.ExitCode = "interrupted", &now, -1
			st.AddMessage("system", fmt.Sprintf("⚠ Zadanie w tle „%s” zostało przerwane (restart Fabryki). Log: %s", j.Title, a.jobLogPath(pid, j.ID)), 0, "")
		}
	})
	for _, j := range alive {
		go func(j BgJob) {
			for processAlive(j.PID) {
				time.Sleep(15 * time.Second)
			}
			a.finishJob(pid, j.ID, "done", -1, "Proces działał dalej po restarcie Fabryki – kod wyjścia nieznany, oceń wynik po logu.")
		}(j)
	}
}

func processAlive(pid int) bool {
	if runtime.GOOS == "windows" {
		out, err := exec.Command("tasklist", "/FI", "PID eq "+strconv.Itoa(pid), "/NH", "/FO", "CSV").Output()
		return err == nil && strings.Contains(string(out), "\""+strconv.Itoa(pid)+"\"")
	}
	p, err := os.FindProcess(pid)
	return err == nil && p.Signal(nil) == nil
}

func jobStatusLabel(s string) string {
	return map[string]string{"running": "w toku", "done": "zakończone", "failed": "błąd", "cancelled": "przerwane", "interrupted": "przerwane"}[s]
}

func fmtDuration(d time.Duration) string {
	d = d.Round(time.Second)
	if d < time.Minute {
		return fmt.Sprintf("%d s", int(d.Seconds()))
	}
	if d < time.Hour {
		return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
}

func tailFile(path string, n int) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return "(brak logu)"
	}
	if len(b) > 64<<10 {
		b = b[len(b)-64<<10:]
	}
	lines := strings.Split(strings.TrimRight(strings.ReplaceAll(string(b), "\r", ""), "\n"), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	for i, l := range lines {
		lines[i] = trunc(l, 400)
	}
	return strings.Join(lines, "\n")
}

// jobsContext – zadania w tle dla bloku kontekstu orkiestratora.
func jobsContext(st State) string {
	var sb strings.Builder
	cut := time.Now().Add(-24 * time.Hour)
	for _, j := range st.Jobs {
		if j.Status != "running" && (j.EndedAt == nil || j.EndedAt.Before(cut)) {
			continue
		}
		fmt.Fprintf(&sb, "- [%s] %s (start %s)\n", jobStatusLabel(j.Status), j.Title, j.StartedAt.Format("15:04"))
	}
	if sb.Len() == 0 {
		return ""
	}
	return "Zadania w tle (ostatnie 24 h):\n" + sb.String()
}

// jobWake – budzi orkiestratora wynikiem zadania w tle (podmieniane w testach).
var jobWake func(a *App, pid, prompt string)

func init() {
	jobWake = func(a *App, pid, prompt string) { go a.OrchestratorTurn(pid, "chat", prompt) }
}
