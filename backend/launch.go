package main

import (
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// "▶ Uruchom" – start aplikacji projektu skryptem wskazanym przez użytkownika (w osobnym oknie konsoli),
// "🌐 Otwórz" – adres działającej aplikacji otwierany w nowej karcie przeglądarki.

var launchExts = map[string]bool{".cmd": true, ".bat": true, ".ps1": true}

// resolveScript – ścieżka względna liczy się od katalogu projektu; plik musi istnieć i być skryptem .cmd/.bat/.ps1.
func resolveScript(ws, p string) (string, error) {
	p = strings.Trim(strings.TrimSpace(p), `"'`)
	if p == "" {
		return "", fmt.Errorf("podaj ścieżkę do skryptu uruchamiającego")
	}
	if !filepath.IsAbs(p) {
		p = filepath.Join(ws, p)
	}
	p = filepath.Clean(p)
	if !launchExts[strings.ToLower(filepath.Ext(p))] {
		return "", fmt.Errorf("obsługiwane są skrypty .cmd, .bat i .ps1")
	}
	if fi, err := os.Stat(p); err != nil || fi.IsDir() {
		return "", fmt.Errorf("nie znaleziono pliku %s", p)
	}
	return p, nil
}

func validAppURL(u string) bool {
	pu, err := url.Parse(u)
	return err == nil && (pu.Scheme == "http" || pu.Scheme == "https") && pu.Host != ""
}

// launchCandidates – skrypty w katalogu projektu i w scripts/ (podpowiedzi w formularzu).
func launchCandidates(ws string) []string {
	var out []string
	for _, dir := range []string{"", "scripts"} {
		entries, _ := os.ReadDir(filepath.Join(ws, dir))
		for _, e := range entries {
			if !e.IsDir() && launchExts[strings.ToLower(filepath.Ext(e.Name()))] {
				out = append(out, filepath.Join(dir, e.Name()))
			}
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) registerLaunch(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects/{id}/launch", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		writeJSON(w, 200, map[string]any{"candidates": launchCandidates(a.workspace(s.Snapshot()))})
	}))
	mux.HandleFunc("PUT /api/projects/{id}/launch", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in struct {
			Script string `json:"script"`
			URL    string `json:"url"`
		}
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		in.Script, in.URL = strings.Trim(strings.TrimSpace(in.Script), `"'`), strings.TrimSpace(in.URL)
		if in.Script != "" {
			if _, err := resolveScript(a.workspace(s.Snapshot()), in.Script); err != nil {
				fail(w, 400, err.Error())
				return
			}
		}
		if in.URL != "" && !validAppURL(in.URL) {
			fail(w, 400, "adres musi zaczynać się od http:// albo https://")
			return
		}
		s.Update(func(st *State) { st.Project.RunScript, st.Project.AppURL = in.Script, in.URL })
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))
	mux.HandleFunc("POST /api/projects/{id}/launch", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		st := s.Snapshot()
		p, err := resolveScript(a.workspace(st), st.Project.RunScript)
		if err != nil {
			fail(w, 400, err.Error())
			return
		}
		id := r.PathValue("id")
		apps.Lock()
		if apps.m[id] != nil {
			apps.Unlock()
			fail(w, 409, "aplikacja już działa – najpierw ją zatrzymaj")
			return
		}
		cmd := launchCommand(p)
		cmd.Dir = filepath.Dir(p)
		if err := cmd.Start(); err != nil {
			apps.Unlock()
			fail(w, 500, "nie udało się uruchomić: "+err.Error())
			return
		}
		apps.m[id] = cmd
		apps.Unlock()
		s.Update(func(st *State) { st.Project.AppRunning = true })
		go func() {
			_ = cmd.Wait() // koniec skryptu albo zamknięcie okna konsoli
			apps.Lock()
			if apps.m[id] == cmd {
				delete(apps.m, id)
			}
			apps.Unlock()
			if s := a.store(id); s != nil {
				s.Update(func(st *State) { st.Project.AppRunning = false })
			}
		}()
		writeJSON(w, 200, map[string]string{"ok": "1"})
	}))
	mux.HandleFunc("POST /api/projects/{id}/launch/stop", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		apps.Lock()
		cmd := apps.m[r.PathValue("id")]
		apps.Unlock()
		if cmd == nil || cmd.Process == nil {
			s.Update(func(st *State) { st.Project.AppRunning = false })
			writeJSON(w, 200, map[string]string{"ok": "1"})
			return
		}
		killTree(cmd.Process.Pid)                       // konsola razem ze wszystkim, co skrypt w niej uruchomił (serwery, procesy potomne)
		writeJSON(w, 200, map[string]string{"ok": "1"}) // AppRunning wyzeruje goroutine czekająca na proces
	}))
}

// apps – aplikacje uruchomione przyciskiem ▶ (projekt → proces konsoli)
var apps = struct {
	sync.Mutex
	m map[string]*exec.Cmd
}{m: map[string]*exec.Cmd{}}

// launchArgs – okno zostaje otwarte po zakończeniu skryptu, żeby było widać błędy.
func launchArgs(script string) []string {
	if strings.EqualFold(filepath.Ext(script), ".ps1") {
		return []string{"powershell.exe", "-NoExit", "-ExecutionPolicy", "Bypass", "-File", script}
	}
	return []string{"cmd.exe", "/k", script}
}
