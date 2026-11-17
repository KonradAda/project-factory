package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretLike(t *testing.T) {
	got := secretLike([]string{".env", ".env.example", "config/.env.prod", "factory.local.env", "factory.local.env.example",
		"certs/server.pem", "src/main.go", "README.md", "keys/id_rsa"})
	want := ".env,config/.env.prod,factory.local.env,certs/server.pem,keys/id_rsa"
	if strings.Join(got, ",") != want {
		t.Fatalf("secretLike = %v", got)
	}
}

func TestPublishToBareRemote(t *testing.T) {
	a, pid, ws := newTestProject(t)
	bare := filepath.Join(t.TempDir(), "remote.git")
	if out, err := gitRun(filepath.Dir(bare), "init", "-q", "--bare", bare); err != nil {
		t.Fatal(out)
	}
	// gałąź zadania nie powinna trafić na zdalne repo
	gitRun(ws, "branch", "factory/task-1")

	if _, err := a.publish(pid, publishReq{}); err == nil {
		t.Fatal("bez adresu i bez origin powinien być błąd")
	}
	if _, err := a.publish(pid, publishReq{RemoteURL: "file:///x; rm -rf"}); err == nil {
		t.Fatal("nieprawidłowy adres powinien być odrzucony")
	}
	// adres lokalny – ustawiamy origin ręcznie (walidacja przepuszcza tylko https/ssh)
	gitRun(ws, "remote", "add", "origin", bare)
	if out, err := a.publish(pid, publishReq{Tag: "v0.1.0-mvp"}); err != nil {
		t.Fatalf("publish: %v\n%s", err, out)
	}
	refs, _ := gitRun(bare, "for-each-ref", "--format=%(refname)")
	if !strings.Contains(refs, "refs/heads/main") || !strings.Contains(refs, "refs/tags/v0.1.0-mvp") || strings.Contains(refs, "factory/") {
		t.Fatalf("refs na zdalnym: %s", refs)
	}
	ps := a.publishStatus(ws)
	if ps.Ahead != 0 || ps.Remote != bare || len(ps.Tags) != 1 {
		t.Fatalf("status: %+v", ps)
	}
	if _, err := a.publish(pid, publishReq{Tag: "v0.1.0-mvp"}); err == nil {
		t.Fatal("powtórzony tag powinien być odrzucony")
	}

	// plik z sekretem blokuje publikację
	write(t, filepath.Join(ws, ".env"), "KEY=1\n")
	gitRun(ws, "add", "-f", ".env")
	gitRun(ws, "commit", "-q", "-m", "oops")
	if _, err := a.publish(pid, publishReq{}); err == nil || !strings.Contains(err.Error(), ".env") {
		t.Fatalf("oczekiwany błąd o .env, jest: %v", err)
	}
}
