package main

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Obrazy załączane w czacie (wklejone zrzuty ekranu itp.). Trzymane poza repozytorium projektu:
// data/projects/<id>/uploads/<plik>. Orkiestrator ogląda je narzędziem Read (obsługuje obrazy).

const (
	maxImageBytes   = 10 << 20 // na jeden obraz
	maxImagesPerMsg = 8
)

var imageExt = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

var uploadNameRe = regexp.MustCompile(`^[a-zA-Z0-9_-]+\.(png|jpg|gif|webp)$`)

type ImageIn struct {
	Name string `json:"name"`
	Data string `json:"data"` // data URL (data:image/png;base64,...) albo czyste base64
}

func (a *App) uploadsDir(pid string) string {
	return filepath.Join(a.dataDir, "projects", pid, "uploads")
}

// saveImages dekoduje i zapisuje obrazy; zwraca nazwy plików (w katalogu uploads projektu).
func (a *App) saveImages(pid string, imgs []ImageIn) ([]string, error) {
	if len(imgs) > maxImagesPerMsg {
		return nil, fmt.Errorf("za dużo obrazów (max %d)", maxImagesPerMsg)
	}
	var names []string
	for i, im := range imgs {
		data := im.Data
		if j := strings.Index(data, ","); strings.HasPrefix(data, "data:") && j > 0 {
			data = data[j+1:]
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("obraz %d: niepoprawne dane", i+1)
		}
		if len(raw) > maxImageBytes {
			return nil, fmt.Errorf("obraz %d jest za duży (max %d MB)", i+1, maxImageBytes>>20)
		}
		ext, ok := imageExt[http.DetectContentType(raw)]
		if !ok {
			return nil, fmt.Errorf("obraz %d: nieobsługiwany format (PNG, JPG, GIF, WEBP)", i+1)
		}
		names = append(names, newID()+ext)
		if err := os.MkdirAll(a.uploadsDir(pid), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(filepath.Join(a.uploadsDir(pid), names[len(names)-1]), raw, 0o644); err != nil {
			return nil, err
		}
	}
	return names, nil
}

// imagesPromptNote – informacja dla orkiestratora o załączonych obrazach (pełne ścieżki do obejrzenia narzędziem Read).
func (a *App) imagesPromptNote(pid string, names []string) string {
	if len(names) == 0 {
		return ""
	}
	var sb strings.Builder
	sb.WriteString("\n\nUżytkownik załączył obrazy (np. zrzuty ekranu). Obejrzyj każdy narzędziem Read, podając pełną ścieżkę:\n")
	for _, n := range names {
		fmt.Fprintf(&sb, "- %s\n", filepath.Join(a.uploadsDir(pid), n))
	}
	sb.WriteString("Pliki leżą poza repozytorium projektu. Jeśli obraz będzie potrzebny agentom (np. wzór wyglądu), skopiuj go do docs/assets/ " +
		"i podaj tę ścieżkę w opisie zadania; ustalenia z obrazu zapisz w dokumentacji.")
	return sb.String()
}

func (a *App) serveUpload(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !uploadNameRe.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeFile(w, r, filepath.Join(a.uploadsDir(r.PathValue("id")), name))
}
