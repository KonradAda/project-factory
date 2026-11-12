package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pngDataURL(t *testing.T) string {
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func TestSaveImages(t *testing.T) {
	a := NewApp(t.TempDir())
	names, err := a.saveImages("p1", []ImageIn{{Name: "zrzut.png", Data: pngDataURL(t)}})
	if err != nil || len(names) != 1 || !strings.HasSuffix(names[0], ".png") {
		t.Fatalf("names=%v err=%v", names, err)
	}
	if _, err := os.Stat(filepath.Join(a.uploadsDir("p1"), names[0])); err != nil {
		t.Fatal(err)
	}
	if !uploadNameRe.MatchString(names[0]) {
		t.Errorf("nazwa %q nie przejdzie walidacji przy pobieraniu", names[0])
	}
	note := a.imagesPromptNote("p1", names)
	if !strings.Contains(note, filepath.Join(a.uploadsDir("p1"), names[0])) {
		t.Errorf("brak pełnej ścieżki w poleceniu: %s", note)
	}

	// nie-obraz i śmieci są odrzucane
	txt := "data:image/png;base64," + base64.StdEncoding.EncodeToString([]byte("to nie jest obraz"))
	if _, err := a.saveImages("p1", []ImageIn{{Data: txt}}); err == nil {
		t.Error("przyjęto plik tekstowy")
	}
	if _, err := a.saveImages("p1", []ImageIn{{Data: "%%%"}}); err == nil {
		t.Error("przyjęto niepoprawne base64")
	}
}

func TestServeUploadRejectsTraversal(t *testing.T) {
	a := NewApp(t.TempDir())
	for _, name := range []string{"..%2Fstate.json", "x.exe", "a.png.txt"} {
		req := httptest.NewRequest("GET", "/x", nil)
		req.SetPathValue("id", "p1")
		req.SetPathValue("name", name)
		rec := httptest.NewRecorder()
		a.serveUpload(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s: kod %d", name, rec.Code)
		}
	}
}
