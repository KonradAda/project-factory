package main

import (
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"path"
	"regexp"
	"strings"
	"time"
)

// Publikacja projektu na GitHub (albo inny zdalny git): Fabryka – nie agenci – dodaje remote "origin"
// i wypycha gałąź główną (bez gałęzi zadań factory/task-*), opcjonalnie z tagiem wersji, np. v0.1.0-mvp.
// Wypychane są tylko zacommitowane zmiany – niedokończona praca agenta w katalogu nie trafia na zdalne repo.

type PublishStatus struct {
	Remote     string   `json:"remote"`
	Branch     string   `json:"branch"`
	Head       string   `json:"head"`
	Ahead      int      `json:"ahead"` // commity nie wysłane na origin (-1 = gałąź jeszcze nie wysłana)
	Tags       []string `json:"tags"`
	Gh         bool     `json:"gh"`                   // dostępne gh CLI – można utworzyć repo z Fabryki
	Suspicious []string `json:"suspicious,omitempty"` // śledzone pliki wyglądające na sekrety
}

var (
	remoteURLRe = regexp.MustCompile(`^(https://[\w.-]+(:\d+)?/[\w./~-]+|git@[\w.-]+:[\w./~-]+|ssh://[\w@.:/~-]+)$`)
	tagRe       = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,60}$`)
	repoNameRe  = regexp.MustCompile(`^([A-Za-z0-9_.-]+/)?[A-Za-z0-9_.-]{1,100}$`)
)

// secretLike – śledzone pliki, których nie chcemy wysłać (prawdziwe ustawienia komputera, klucze).
func secretLike(files []string) []string {
	var out []string
	for _, f := range files {
		b := strings.ToLower(path.Base(f))
		if strings.HasSuffix(b, ".example") || strings.HasSuffix(b, ".sample") || strings.HasSuffix(b, ".template") {
			continue
		}
		switch {
		case b == ".env", strings.HasPrefix(b, ".env."), strings.HasSuffix(b, ".local.env"),
			strings.HasSuffix(b, ".pem"), strings.HasSuffix(b, ".key"), strings.HasSuffix(b, ".pfx"), strings.HasSuffix(b, ".p12"),
			b == "id_rsa", b == "id_ed25519", b == "credentials.json", b == "secrets.json", b == ".npmrc", b == ".pypirc":
			out = append(out, f)
		}
	}
	return out
}

func gitRunTimeout(dir string, d time.Duration, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), d)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return string(out), fmt.Errorf("przekroczono czas (%s) – sprawdź logowanie do gita (Git Credential Manager mógł czekać na okno logowania)", d)
	}
	return string(out), err
}

func (a *App) publishStatus(ws string) PublishStatus {
	var ps PublishStatus
	r, _ := gitRun(ws, "remote", "get-url", "origin")
	ps.Remote = strings.TrimSpace(r)
	ps.Branch = currentBranch(ws)
	h, _ := gitRun(ws, "log", "-1", "--format=%h %s")
	ps.Head = strings.TrimSpace(h)
	ps.Ahead = -1
	if ps.Remote != "" && ps.Branch != "" {
		if out, err := gitRun(ws, "rev-list", "--count", "origin/"+ps.Branch+"..HEAD"); err == nil {
			fmt.Sscanf(strings.TrimSpace(out), "%d", &ps.Ahead)
		}
	}
	if t, err := gitRun(ws, "tag", "--sort=-creatordate"); err == nil {
		for _, l := range strings.Split(strings.TrimSpace(t), "\n") {
			if l = strings.TrimSpace(l); l != "" {
				ps.Tags = append(ps.Tags, l)
			}
		}
	}
	_, err := exec.LookPath("gh")
	ps.Gh = err == nil
	if ls, err := gitRun(ws, "ls-files"); err == nil {
		ps.Suspicious = secretLike(strings.Split(strings.TrimSpace(ls), "\n"))
	}
	return ps
}

type publishReq struct {
	RemoteURL string `json:"remoteUrl"` // istniejące (puste) repo, np. https://github.com/user/app.git
	Create    string `json:"create"`    // albo: nazwa repo do utworzenia przez gh CLI
	Public    bool   `json:"public"`    // gh: repo publiczne (domyślnie prywatne)
	Tag       string `json:"tag"`       // opcjonalny tag wersji, np. v0.1.0-mvp
	Message   string `json:"message"`   // opis tagu
}

func (a *App) publish(pid string, in publishReq) (string, error) {
	s := a.store(pid)
	st := s.Snapshot()
	ws := a.workspace(st)
	mu := a.gitLock(pid)
	mu.Lock()
	defer mu.Unlock()

	if bad := a.publishStatus(ws).Suspicious; len(bad) > 0 {
		return "", fmt.Errorf("w repozytorium są śledzone pliki wyglądające na sekrety: %s – usuń je z gita (git rm --cached) i dodaj do .gitignore", strings.Join(bad, ", "))
	}
	branch := currentBranch(ws)
	if branch == "" || branch == "HEAD" {
		return "", fmt.Errorf("nie udało się ustalić gałęzi głównej")
	}
	if probs := publishSizeProblems(ws, branch); len(probs) > 0 {
		return "", fmt.Errorf("repozytorium jest za duże do wypchnięcia na GitHuba: %s. Usuń te pliki z historii (np. git filter-repo --path <ścieżka> --invert-paths), dopisz je do .gitignore i spróbuj ponownie",
			strings.Join(probs, "; "))
	}
	in.RemoteURL, in.Create, in.Tag = strings.TrimSpace(in.RemoteURL), strings.TrimSpace(in.Create), strings.TrimSpace(in.Tag)
	var log strings.Builder

	cur, _ := gitRun(ws, "remote", "get-url", "origin")
	cur = strings.TrimSpace(cur)
	switch {
	case in.RemoteURL != "":
		if !remoteURLRe.MatchString(in.RemoteURL) {
			return "", fmt.Errorf("nieprawidłowy adres repozytorium (oczekiwane https://github.com/<user>/<repo>.git lub git@github.com:<user>/<repo>.git)")
		}
		if cur == "" {
			if out, err := gitRun(ws, "remote", "add", "origin", in.RemoteURL); err != nil {
				return "", fmt.Errorf("git remote add: %s", strings.TrimSpace(out))
			}
		} else if cur != in.RemoteURL {
			if out, err := gitRun(ws, "remote", "set-url", "origin", in.RemoteURL); err != nil {
				return "", fmt.Errorf("git remote set-url: %s", strings.TrimSpace(out))
			}
		}
		cur = in.RemoteURL
	case in.Create != "" && cur == "":
		if !repoNameRe.MatchString(in.Create) {
			return "", fmt.Errorf("nieprawidłowa nazwa repozytorium")
		}
		vis := "--private"
		if in.Public {
			vis = "--public"
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		cmd := exec.CommandContext(ctx, "gh", "repo", "create", in.Create, vis, "--source", ".", "--remote", "origin")
		cmd.Dir = ws
		out, err := cmd.CombinedOutput()
		log.Write(out)
		if err != nil {
			return log.String(), fmt.Errorf("gh repo create: %s", trunc(strings.TrimSpace(string(out)), 500))
		}
		cur, _ = gitRun(ws, "remote", "get-url", "origin")
		cur = strings.TrimSpace(cur)
	case cur == "":
		return "", fmt.Errorf("podaj adres repozytorium (utwórz puste repo na GitHubie, bez README) albo nazwę do utworzenia przez gh")
	}

	if in.Tag != "" {
		if !tagRe.MatchString(in.Tag) {
			return "", fmt.Errorf("nieprawidłowa nazwa tagu")
		}
		if _, err := gitRun(ws, "rev-parse", "--verify", "--quiet", "refs/tags/"+in.Tag); err == nil {
			return "", fmt.Errorf("tag %s już istnieje – wybierz inną wersję", in.Tag)
		}
		msg := strings.TrimSpace(in.Message)
		if msg == "" {
			msg = st.Project.Name + " " + in.Tag
		}
		if out, err := gitRun(ws, "tag", "-a", in.Tag, "-m", msg); err != nil {
			return "", fmt.Errorf("git tag: %s", strings.TrimSpace(out))
		}
	}

	args := []string{"push", "-u", "origin", "refs/heads/" + branch + ":refs/heads/" + branch}
	if in.Tag != "" {
		args = append(args, "refs/tags/"+in.Tag)
	}
	out, err := gitRunTimeout(ws, 5*time.Minute, args...)
	log.WriteString(out)
	if err != nil {
		if in.Tag != "" { // tag zostaw tylko, gdy trafił na zdalne repo – można ponowić z tą samą nazwą
			_, _ = gitRun(ws, "tag", "-d", in.Tag)
		}
		return log.String(), fmt.Errorf("git push nie powiódł się: %s (%v)", trunc(strings.TrimSpace(out), 600), err)
	}

	note := fmt.Sprintf("🚀 Wysłano gałąź %s na %s", branch, cur)
	if in.Tag != "" {
		note += " z tagiem " + in.Tag
	}
	s.Update(func(st *State) { st.AddMessage("system", note+".", 0, "") })
	return log.String(), nil
}

func (a *App) registerPublish(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/projects/{id}/publish", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		writeJSON(w, 200, a.publishStatus(a.workspace(s.Snapshot())))
	}))
	mux.HandleFunc("POST /api/projects/{id}/publish", a.withProject(func(w http.ResponseWriter, r *http.Request, s *ProjectStore) {
		var in publishReq
		if err := readJSON(r, &in); err != nil {
			fail(w, 400, err.Error())
			return
		}
		out, err := a.publish(r.PathValue("id"), in)
		if err != nil {
			writeJSON(w, 400, map[string]string{"error": err.Error(), "log": out})
			return
		}
		writeJSON(w, 200, map[string]any{"log": out, "status": a.publishStatus(a.workspace(s.Snapshot()))})
	}))
}
