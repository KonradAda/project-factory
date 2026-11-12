package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// UsageWindow – okno limitu subskrypcji Claude (np. five_hour, seven_day), z rate_limit_event CLI.
type UsageWindow struct {
	Utilization float64 `json:"utilization"` // 0..1
	ResetsAt    int64   `json:"resetsAt"`    // unix sec
	Status      string  `json:"status"`
}

type Usage struct {
	Windows   map[string]UsageWindow `json:"windows"`
	UpdatedAt time.Time              `json:"updatedAt"`
}

type usageTracker struct {
	mu         sync.Mutex
	u          Usage
	refreshing bool
}

func (a *App) usagePath() string { return filepath.Join(a.dataDir, "usage.json") }

func (a *App) loadUsage() {
	if b, err := os.ReadFile(a.usagePath()); err == nil {
		_ = json.Unmarshal(b, &a.usage.u)
	}
}

func (a *App) updateUsage(w map[string]UsageWindow) {
	a.usage.mu.Lock()
	if a.usage.u.Windows == nil {
		a.usage.u.Windows = map[string]UsageWindow{}
	}
	for k, v := range w {
		a.usage.u.Windows[k] = v
	}
	a.usage.u.UpdatedAt = time.Now()
	b, _ := json.MarshalIndent(a.usage.u, "", "  ")
	snap := a.usage.u
	a.usage.mu.Unlock()
	_ = os.WriteFile(a.usagePath(), b, 0o644)
	a.hub.Pub("usage", snap)
}

func (a *App) Usage() Usage {
	a.usage.mu.Lock()
	defer a.usage.mu.Unlock()
	out := Usage{Windows: map[string]UsageWindow{}, UpdatedAt: a.usage.u.UpdatedAt}
	for k, v := range a.usage.u.Windows {
		out.Windows[k] = v
	}
	return out
}

// usageBlock – czy limit 5h przekroczył próg z ustawień; zwraca czas odnowienia.
func (a *App) usageBlock() (bool, float64, int64) {
	pct := a.config().UsageStopPercent
	if pct <= 0 || pct >= 100 {
		return false, 0, 0
	}
	w, ok := a.Usage().Windows["five_hour"]
	if !ok || w.ResetsAt <= time.Now().Unix() {
		return false, 0, 0
	}
	used := w.Utilization * 100
	return used >= pct, used, w.ResetsAt
}

// RefreshUsage – minimalne wywołanie (haiku, bez narzędzi), tylko po to, by odczytać stan limitów.
func (a *App) RefreshUsage() {
	a.usage.mu.Lock()
	if a.usage.refreshing {
		a.usage.mu.Unlock()
		return
	}
	a.usage.refreshing = true
	a.usage.mu.Unlock()
	defer func() {
		a.usage.mu.Lock()
		a.usage.refreshing = false
		a.usage.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	_, _ = a.runClaude(ctx, ClaudeRequest{
		Dir: a.dataDir, Model: "haiku", Prompt: "Odpowiedz tylko: OK", Tools: "Read",
		SessionID: newUUID(),
	})
}
