package main

// Bezpiecznik automatycznych commitów Fabryki.
// Wcześniej każdy commit robił `git add -A`, więc folder utworzony przez agenta w katalogu projektu (np. osobny venv
// .nano/ – 25 tys. plików, kilka GB), o którym zapomniano w .gitignore, trafiał w całości do historii i repo
// nie nadawało się do publikacji. Teraz:
//   - zmiany w plikach śledzonych idą zawsze (git add -u),
//   - nowe pliki są dodawane pojedynczo, z pominięciem dużych folderów / dużych plików (lista wraca do wywołującego,
//     który pokazuje użytkownikowi ostrzeżenie),
//   - commit „aktualizacja dokumentów” w katalogu głównym bierze z nowych plików tylko dokumenty,
//   - .git/info/exclude każdego repo dostaje stałą listę wykluczeń (działa nawet bez .gitignore w projekcie).

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

type commitLimits struct {
	MaxFiles     int   // max nowych plików w jednym folderze głównym (0 = bez limitu)
	MaxBytes     int64 // max łączny rozmiar nowych plików w jednym folderze głównym
	MaxFileBytes int64 // max rozmiar pojedynczego nowego pliku
}

var defaultCommitLimits = commitLimits{MaxFiles: 500, MaxBytes: 20 << 20, MaxFileBytes: 10 << 20}

// importCommitLimits – stan wyjściowy importowanego projektu: liczba plików w src/ bywa duża i jest w porządku,
// pilnujemy tylko rozmiaru (środowiska, modele, dane).
var importCommitLimits = commitLimits{MaxBytes: 20 << 20, MaxFileBytes: 10 << 20}

// skippedPath – nowy plik lub folder, który bezpiecznik pominął w commicie.
type skippedPath struct {
	Path  string // folder (z „/” na końcu) albo pojedynczy plik
	Files int
	Bytes int64
}

func (s skippedPath) String() string {
	if s.Files > 1 || strings.HasSuffix(s.Path, "/") {
		return fmt.Sprintf("%s (%d plików, %s)", s.Path, s.Files, humanBytes(s.Bytes))
	}
	return fmt.Sprintf("%s (%s)", s.Path, humanBytes(s.Bytes))
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.0f KB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}

// gitCommit – commit wszystkich zmian z bezpiecznikiem dla dużych nowych plików. Zwraca pominięte ścieżki.
func gitCommit(dir, msg string) []skippedPath {
	return gitCommitWith(dir, msg, nil, defaultCommitLimits)
}

// gitCommitDocs – commit „aktualizacja dokumentów” w katalogu głównym: pliki śledzone + nowe dokumenty Fabryki.
// Inne nowe pliki zostają nieśledzone (to nie jest moment na wciąganie pracy agentów ani ich środowisk).
func gitCommitDocs(dir, msg string) []skippedPath {
	return gitCommitWith(dir, msg, isFactoryDoc, defaultCommitLimits)
}

func gitCommitWith(dir, msg string, keep func(string) bool, lim commitLimits) []skippedPath {
	ensureGitExclude(dir)
	_, _ = gitRun(dir, "add", "-u")
	// bezpiecznik liczony na wszystkich nowych plikach – duży folder zgłaszamy także przy commicie samych dokumentów
	allowed, skipped := splitUntracked(dir, untrackedFiles(dir), lim)
	if keep != nil {
		kept := allowed[:0]
		for _, f := range allowed {
			if keep(f) {
				kept = append(kept, f)
			}
		}
		allowed = kept
	}
	if len(allowed) > 0 {
		_, _ = gitRunInput(dir, strings.Join(allowed, "\x00"), "--literal-pathspecs", "add", "--pathspec-from-file=-", "--pathspec-file-nul")
	}
	_, _ = gitRun(dir, "commit", "-q", "-m", msg)
	return skipped
}

// isFactoryDoc – dokumenty, które orkiestrator zapisuje w katalogu głównym projektu.
func isFactoryDoc(rel string) bool {
	rel = filepath.ToSlash(rel)
	switch {
	case rel == ".gitignore", rel == ".gitattributes":
		return true
	case strings.HasPrefix(rel, "docs/"):
		return true
	case !strings.Contains(rel, "/") && strings.HasSuffix(strings.ToLower(rel), ".md"):
		return true
	}
	return false
}

// untrackedFiles – nowe, nieignorowane pliki (każdy osobno – `git status --porcelain` zwija folder do jednej linii).
func untrackedFiles(dir string) []string {
	out, err := gitRun(dir, "ls-files", "--others", "--exclude-standard", "-z")
	if err != nil {
		return nil
	}
	var files []string
	for _, f := range strings.Split(out, "\x00") {
		if f != "" {
			files = append(files, f)
		}
	}
	return files
}

// splitUntracked – dzieli nowe pliki na dozwolone i pominięte. Pojedynczy za duży plik jest pomijany sam;
// folder główny z za dużą liczbą lub łącznym rozmiarem nowych plików – w całości.
func splitUntracked(dir string, files []string, lim commitLimits) (allowed []string, skipped []skippedPath) {
	type group struct {
		files []string
		bytes int64
		isDir bool
	}
	groups := map[string]*group{}
	for _, f := range files {
		var size int64
		if fi, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(f))); err == nil {
			size = fi.Size()
		}
		if lim.MaxFileBytes > 0 && size > lim.MaxFileBytes {
			skipped = append(skipped, skippedPath{Path: f, Files: 1, Bytes: size})
			continue
		}
		key, isDir := f, false
		if i := strings.Index(f, "/"); i >= 0 {
			key, isDir = f[:i+1], true
		}
		g := groups[key]
		if g == nil {
			g = &group{isDir: isDir}
			groups[key] = g
		}
		g.files = append(g.files, f)
		g.bytes += size
	}
	for key, g := range groups {
		if g.isDir && ((lim.MaxFiles > 0 && len(g.files) > lim.MaxFiles) || (lim.MaxBytes > 0 && g.bytes > lim.MaxBytes)) {
			skipped = append(skipped, skippedPath{Path: key, Files: len(g.files), Bytes: g.bytes})
			continue
		}
		allowed = append(allowed, g.files...)
	}
	sort.Strings(allowed)
	sort.Slice(skipped, func(i, j int) bool { return skipped[i].Bytes > skipped[j].Bytes })
	return allowed, skipped
}

func gitRunInput(dir, input string, args ...string) (string, error) {
	full := append([]string{"-c", "user.name=Projects Factory", "-c", "user.email=factory@localhost", "-c", "core.autocrlf=false"}, args...)
	cmd := exec.Command("git", full...)
	cmd.Dir = dir
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// ---- stała lista wykluczeń w .git/info/exclude ----

const excludeMarker = "# --- Projects Factory: stałe wykluczenia ---"

// standardExcludes – środowiska, zależności, cache i wagi modeli; nigdy nie powinny trafić do repo.
// Reguły z .gitignore projektu mają pierwszeństwo (np. „!tests/fixtures/**”).
var standardExcludes = []string{
	"node_modules/",
	"venv/",
	".venv*/",
	"__pycache__/",
	"*.py[cod]",
	".pytest_cache/",
	".mypy_cache/",
	".ruff_cache/",
	".tox/",
	"*.safetensors",
	"*.pt",
	"*.pth",
	"*.ckpt",
	"*.gguf",
	"*.onnx",
	".DS_Store",
	"Thumbs.db",
}

var excludeDone sync.Map // katalog .git (wspólny) -> struct{}

// ensureGitExclude – dopisuje stałe wykluczenia do info/exclude repozytorium (wspólnego dla wszystkich worktree).
func ensureGitExclude(dir string) {
	out, err := gitRun(dir, "rev-parse", "--git-common-dir")
	if err != nil {
		return
	}
	common := strings.TrimSpace(out)
	if !filepath.IsAbs(common) {
		common = filepath.Join(dir, common)
	}
	if _, done := excludeDone.Load(common); done {
		return
	}
	p := filepath.Join(common, "info", "exclude")
	cur, _ := os.ReadFile(p)
	if !strings.Contains(string(cur), excludeMarker) {
		var sb strings.Builder
		sb.Write(cur)
		if len(cur) > 0 && !strings.HasSuffix(string(cur), "\n") {
			sb.WriteString("\n")
		}
		sb.WriteString(excludeMarker + "\n" + strings.Join(standardExcludes, "\n") + "\n")
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if os.WriteFile(p, []byte(sb.String()), 0o644) != nil {
			return
		}
	}
	excludeDone.Store(common, struct{}{})
}

// ---- ostrzeżenie dla użytkownika ----

func skippedWarning(skipped []skippedPath) string {
	var sb strings.Builder
	sb.WriteString("⚠ Fabryka nie zacommitowała dużych, nowych plików w projekcie:\n")
	for i, s := range skipped {
		if i == 10 {
			fmt.Fprintf(&sb, "- … i %d innych\n", len(skipped)-10)
			break
		}
		fmt.Fprintf(&sb, "- %s\n", s)
	}
	sb.WriteString("Jeśli to środowisko, zależności, dane lub modele – dopisz je do .gitignore (np. ")
	var pats []string
	for i, s := range skipped {
		if i == 3 {
			break
		}
		pats = append(pats, "`"+s.Path+"`")
	}
	sb.WriteString(strings.Join(pats, ", "))
	sb.WriteString("). Jeśli naprawdę mają być w repozytorium – dodaj je ręcznie (git add) albo przez Git LFS.")
	return sb.String()
}

// reportSkipped – pokazuje ostrzeżenie w czacie projektu; ten sam zestaw ścieżek tylko raz (commit jest po każdym etapie).
func (a *App) reportSkipped(pid string, skipped []skippedPath) {
	if len(skipped) == 0 || pid == "" {
		return
	}
	paths := make([]string, len(skipped))
	for i, s := range skipped {
		paths[i] = s.Path
	}
	sort.Strings(paths)
	key := strings.Join(paths, "\x00")
	if prev, ok := a.skipWarned.Load(pid); ok && prev.(string) == key {
		return
	}
	a.skipWarned.Store(pid, key)
	if s := a.store(pid); s != nil {
		msg := skippedWarning(skipped)
		s.Update(func(st *State) { st.AddMessage("system", msg, 0, "") })
	}
}

// ---- kontrola przed publikacją ----

var (
	githubFileLimit int64 = 100 << 20 // GitHub odrzuca pliki > 100 MB
	githubPushLimit int64 = 2 << 30   // i pushe > 2 GB
)

// publishSizeProblems – pliki > 100 MB w historii wypychanej gałęzi i za duże repozytorium; pusty wynik = OK.
func publishSizeProblems(ws, branch string) []string {
	var problems []string
	big := map[string]int64{}
	if out, err := gitRun(ws, "cat-file", "--batch-all-objects", "--batch-check=%(objecttype) %(objectname) %(objectsize)"); err == nil {
		for _, l := range strings.Split(out, "\n") {
			var typ, sha string
			var size int64
			if n, _ := fmt.Sscanf(l, "%s %s %d", &typ, &sha, &size); n == 3 && typ == "blob" && size > githubFileLimit {
				big[sha] = size
			}
		}
	}
	if len(big) > 0 {
		if out, err := gitRun(ws, "rev-list", "--objects", "refs/heads/"+branch); err == nil {
			seen := map[string]bool{}
			for _, l := range strings.Split(out, "\n") {
				sha, path, _ := strings.Cut(strings.TrimSpace(l), " ")
				if size, ok := big[sha]; ok && !seen[sha] {
					seen[sha] = true
					problems = append(problems, fmt.Sprintf("plik %s (%s) jest w historii – GitHub przyjmuje pliki do 100 MB", path, humanBytes(size)))
				}
			}
		}
	}
	if len(problems) > 5 {
		problems = append(problems[:5], fmt.Sprintf("… i %d innych plików > 100 MB", len(problems)-5))
	}
	if out, err := gitRun(ws, "count-objects", "-v"); err == nil {
		var total int64
		for _, l := range strings.Split(out, "\n") {
			var kb int64
			if strings.HasPrefix(l, "size-pack:") || strings.HasPrefix(l, "size:") {
				_, v, _ := strings.Cut(l, ":")
				fmt.Sscanf(strings.TrimSpace(v), "%d", &kb)
				total += kb << 10
			}
		}
		if total > githubPushLimit {
			problems = append(problems, fmt.Sprintf("repozytorium zajmuje %s – GitHub odrzuca wypchnięcia powyżej 2 GB", humanBytes(total)))
		}
	}
	return problems
}
