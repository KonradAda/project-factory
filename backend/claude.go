package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// LogEvent – uproszczone zdarzenie z sesji Claude CLI (do podglądu na żywo).
type LogEvent struct {
	T    time.Time `json:"t"`
	Kind string    `json:"kind"` // text | tool | tool_result | result | error | info
	Text string    `json:"text"`
}

type ClaudeRequest struct {
	Dir              string
	Model            string
	Effort           string
	SystemPromptFile string
	Prompt           string
	SessionID        string
	Resume           bool
	Schema           string
	Tools            string // lista narzędzi (po przecinku); pusta = domyślne
	OnEvent          func(LogEvent)
}

type ClaudeResult struct {
	SessionID   string
	Text        string
	Structured  json.RawMessage
	CostUSD     float64
	IsError     bool
	RateLimited bool
	ResetsAt    int64
	// rozmiar kontekstu przy ostatnim wywołaniu modelu (input + cache) – miara "ciężkości" sesji
	ContextTokens int
	// zużycie tokenów w tym wywołaniu CLI (suma usage z wyników; bez wyniku – z wiadomości asystenta)
	Tokens Tokens
}

type usageJSON struct {
	Input       int `json:"input_tokens"`
	CacheRead   int `json:"cache_read_input_tokens"`
	CacheCreate int `json:"cache_creation_input_tokens"`
	Output      int `json:"output_tokens"`
}

func (u *usageJSON) tokens() Tokens {
	if u == nil {
		return Tokens{}
	}
	return Tokens{Input: u.Input, CacheCreate: u.CacheCreate, CacheRead: u.CacheRead, Output: u.Output}
}

type streamMsg struct {
	Type          string          `json:"type"`
	Subtype       string          `json:"subtype"`
	SessionID     string          `json:"session_id"`
	Message       json.RawMessage `json:"message"`
	ParentToolUse *string         `json:"parent_tool_use_id"`
	RateLimitInfo *struct {
		Status         string                 `json:"status"`
		ResetsAt       int64                  `json:"resetsAt"`
		UnifiedWindows map[string]UsageWindow `json:"unifiedWindows"`
	} `json:"rate_limit_info"`
	IsError    bool            `json:"is_error"`
	Result     string          `json:"result"`
	Structured json.RawMessage `json:"structured_output"`
	TotalCost  float64         `json:"total_cost_usd"`
	Usage      *usageJSON      `json:"usage"`
	APIError   any             `json:"api_error_status"`
}

type contentBlock struct {
	Type    string          `json:"type"`
	Text    string          `json:"text"`
	Name    string          `json:"name"`
	Input   json.RawMessage `json:"input"`
	Content json.RawMessage `json:"content"`
	IsError bool            `json:"is_error"`
}

func (a *App) runClaude(ctx context.Context, req ClaudeRequest) (*ClaudeResult, error) {
	args := []string{"-p", "--output-format", "stream-json", "--verbose"}
	args = append(args, permissionArgs(a.config().PermissionMode)...)
	args = append(args, "--strict-mcp-config",
		// oszczędność tokenów: bez listy skilli/komend i z lepszym cache promptu systemowego
		"--disable-slash-commands", "--exclude-dynamic-system-prompt-sections")
	if req.Tools != "" {
		args = append(args, "--tools", req.Tools)
	}
	if req.Model != "" {
		args = append(args, "--model", req.Model)
	}
	if req.Effort != "" {
		args = append(args, "--effort", req.Effort)
	}
	if req.SystemPromptFile != "" {
		args = append(args, "--append-system-prompt-file", req.SystemPromptFile)
	}
	if req.Resume && req.SessionID != "" {
		args = append(args, "--resume", req.SessionID)
	} else if req.SessionID != "" {
		args = append(args, "--session-id", req.SessionID)
	}
	if req.Schema != "" {
		args = append(args, "--json-schema", req.Schema)
	}

	emit := func(kind, text string) {
		if req.OnEvent != nil && strings.TrimSpace(text) != "" {
			req.OnEvent(LogEvent{T: time.Now(), Kind: kind, Text: text})
		}
	}

	cmd := exec.CommandContext(ctx, a.claudePath(), args...)
	cmd.Dir = req.Dir
	cmd.Env = cleanEnv()
	cmd.Stdin = strings.NewReader(req.Prompt)
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			killTree(cmd.Process.Pid)
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("nie udało się uruchomić claude: %w", err)
	}
	emit("info", fmt.Sprintf("start: model=%s sesja=%s", req.Model, req.SessionID))

	res := &ClaudeResult{SessionID: req.SessionID}
	gotResult := false
	// zapas na wypadek braku wyniku (przerwanie): usage z wiadomości asystenta, per id wiadomości
	// (CLI wysyła tę samą wiadomość kilka razy – po jednym bloku treści)
	msgUsage := map[string]Tokens{}
	var resultTokens Tokens
	defer func() {
		if gotResult {
			res.Tokens = resultTokens
			return
		}
		for _, t := range msgUsage {
			res.Tokens.add(t)
		}
	}()
	handle := func(line []byte) {
		if len(bytes.TrimSpace(line)) > 0 {
			var m streamMsg
			if json.Unmarshal(line, &m) == nil {
				if m.SessionID != "" {
					res.SessionID = m.SessionID
				}
				switch m.Type {
				case "assistant", "user":
					if m.Type == "assistant" {
						var u struct {
							ID    string     `json:"id"`
							Usage *usageJSON `json:"usage"`
						}
						if json.Unmarshal(m.Message, &u) == nil && u.ID != "" && u.Usage != nil {
							msgUsage[u.ID] = u.Usage.tokens()
						}
					}
					if m.ParentToolUse != nil && *m.ParentToolUse != "" {
						break // pomijamy wewnętrzne wiadomości subagentów
					}
					var msg struct {
						Content json.RawMessage `json:"content"`
						Usage   *struct {
							Input       int `json:"input_tokens"`
							CacheRead   int `json:"cache_read_input_tokens"`
							CacheCreate int `json:"cache_creation_input_tokens"`
						} `json:"usage"`
					}
					_ = json.Unmarshal(m.Message, &msg)
					if m.Type == "assistant" && msg.Usage != nil {
						if n := msg.Usage.Input + msg.Usage.CacheRead + msg.Usage.CacheCreate; n > 0 {
							res.ContextTokens = n
						}
					}
					var blocks []contentBlock
					if json.Unmarshal(msg.Content, &blocks) != nil {
						break
					}
					for _, b := range blocks {
						switch b.Type {
						case "text":
							if m.Type == "assistant" {
								emit("text", b.Text)
							}
						case "tool_use":
							emit("tool", b.Name+": "+summarizeInput(b.Input))
						case "tool_result":
							emit("tool_result", trunc(flattenContent(b.Content), 400))
						}
					}
				case "rate_limit_event":
					if m.RateLimitInfo != nil && len(m.RateLimitInfo.UnifiedWindows) > 0 {
						a.updateUsage(m.RateLimitInfo.UnifiedWindows)
					}
					if m.RateLimitInfo != nil && m.RateLimitInfo.Status == "rejected" {
						res.RateLimited = true
						res.ResetsAt = m.RateLimitInfo.ResetsAt
						emit("error", "limit użycia osiągnięty, reset: "+time.Unix(m.RateLimitInfo.ResetsAt, 0).Format("15:04"))
					}
				case "result":
					if !gotResult || strings.TrimSpace(m.Result) != "" || len(m.Structured) > 0 {
						res.IsError = m.IsError
						res.Text = m.Result
						res.Structured = m.Structured
					}
					gotResult = true
					resultTokens.add(m.Usage.tokens()) // usage w wyniku dotyczy tylko tego wywołania (też przy --resume)
					if m.TotalCost > res.CostUSD {
						res.CostUSD = m.TotalCost
					}
					if fmt.Sprint(m.APIError) == "429" {
						res.RateLimited = true
					}
					kind := "result"
					if m.IsError {
						kind = "error"
					}
					emit(kind, trunc(m.Result, 2000))
				}
			}
		}
	}

	// Czytanie w osobnej gorutynie. Po "result" nie czekamy na EOF: procesy uruchomione przez
	// agenta w tle (serwery dev itp.) dziedziczą stdout i trzymałyby go otwartym w nieskończoność.
	// Kończymy po 5 s ciszy od ostatniego wyniku (CLI potrafi wysłać kilka wyników, np. dla
	// powiadomień z zadań w tle – bierzemy ostatni niepusty).
	lines := make(chan []byte, 64)
	stopRead := make(chan struct{})
	defer close(stopRead)
	go func() {
		defer close(lines)
		rd := bufio.NewReaderSize(stdout, 1<<20)
		for {
			line, err := rd.ReadBytes('\n')
			if len(line) > 0 {
				select {
				case lines <- line:
				case <-stopRead:
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	var idle <-chan time.Time
read:
	for {
		select {
		case line, ok := <-lines:
			if !ok {
				break read
			}
			handle(line)
			if gotResult {
				idle = time.After(5 * time.Second)
			}
		case <-idle:
			break read
		case <-ctx.Done():
			break read
		}
	}
	waitCh := make(chan error, 1)
	go func() { waitCh <- cmd.Wait() }()
	var werr error
	select {
	case werr = <-waitCh:
	case <-time.After(5 * time.Second):
		// zamykamy tylko proces claude – procesy w tle (np. uruchomiona aplikacja) zostają
		_ = cmd.Process.Kill()
		werr = <-waitCh
	}
	if ctx.Err() != nil {
		emit("info", "przerwano")
		return res, ctx.Err()
	}
	errText := stderr.String()
	if !gotResult {
		if isLimitText(errText) {
			res.RateLimited = true
		}
		emit("error", trunc(errText, 2000))
		return res, fmt.Errorf("claude zakończył się bez wyniku (%v): %s", werr, trunc(errText, 1500))
	}
	if res.IsError && strings.TrimSpace(res.Text) == "" && strings.TrimSpace(errText) != "" {
		res.Text = trunc(strings.TrimSpace(errText), 1500)
	}
	if res.IsError && isLimitText(res.Text) {
		res.RateLimited = true
	}
	if !res.IsError {
		res.RateLimited = false
	}
	return res, nil
}

func (a *App) claudePath() string {
	if p := strings.TrimSpace(os.Getenv("FACTORY_CLAUDE_PATH")); p != "" {
		return p // ustawienie konkretnego komputera (factory.local.env) ma pierwszeństwo przed config.json
	}
	a.cfgMu.Lock()
	defer a.cfgMu.Unlock()
	if a.cfg.ClaudePath != "" {
		return a.cfg.ClaudePath
	}
	return "claude"
}

func isLimitText(s string) bool {
	l := strings.ToLower(s)
	for _, k := range []string{"usage limit", "rate limit", "rate_limit", "limit reached", "hit your limit", "out of extra usage", "429"} {
		if strings.Contains(l, k) {
			return true
		}
	}
	return false
}

func summarizeInput(raw json.RawMessage) string {
	var m map[string]any
	if json.Unmarshal(raw, &m) != nil {
		return trunc(string(raw), 200)
	}
	for _, k := range []string{"command", "file_path", "pattern", "path", "url", "query", "description", "prompt"} {
		if v, ok := m[k]; ok {
			return trunc(fmt.Sprint(v), 300)
		}
	}
	return trunc(string(raw), 200)
}

func flattenContent(raw json.RawMessage) string {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var blocks []contentBlock
	if json.Unmarshal(raw, &blocks) == nil {
		var sb strings.Builder
		for _, b := range blocks {
			if b.Type == "text" {
				sb.WriteString(b.Text)
				sb.WriteString(" ")
			}
		}
		return sb.String()
	}
	return string(raw)
}

func cleanEnv() []string {
	var out []string
	for _, e := range os.Environ() {
		k := strings.SplitN(e, "=", 2)[0]
		switch strings.ToUpper(k) {
		case "CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SSE_PORT":
			continue
		}
		out = append(out, e)
	}
	return out
}

func killTree(pid int) {
	if runtime.GOOS == "windows" {
		_ = exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(pid)).Run()
		return
	}
	if p, err := os.FindProcess(pid); err == nil {
		_ = p.Kill()
	}
}
