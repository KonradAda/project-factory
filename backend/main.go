package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
)

func main() {
	root := flag.String("root", "..", "katalog główny Fabryki (zawiera data/, workspaces/, frontend/)")
	addr := flag.String("addr", "", "adres serwera HTTP (domyślnie FACTORY_ADDR albo 127.0.0.1:47810)")
	flag.Parse()

	absRoot, err := filepath.Abs(*root)
	if err != nil {
		log.Fatal(err)
	}
	// ustawienia konkretnego komputera (nie przenoszone): factory.local.env w katalogu głównym
	loadLocalEnv(filepath.Join(absRoot, "factory.local.env"))
	if *addr == "" {
		*addr = os.Getenv("FACTORY_ADDR")
	}
	if *addr == "" {
		*addr = "127.0.0.1:47810"
	}
	app := NewApp(absRoot)
	if err := app.Load(); err != nil {
		log.Fatal(err)
	}
	go app.keepAwakeLoop()
	go app.cacheCompactLoop()
	go app.scheduleLoop()

	mux := http.NewServeMux()
	app.routes(mux)

	dist := filepath.Join(absRoot, "frontend", "dist")
	files := http.FileServer(http.Dir(dist))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		p := filepath.Join(dist, filepath.Clean(r.URL.Path))
		if st, err := os.Stat(p); err != nil || st.IsDir() {
			http.ServeFile(w, r, filepath.Join(dist, "index.html"))
			return
		}
		files.ServeHTTP(w, r)
	})

	log.Printf("Projects Factory: http://%s  (root: %s)", *addr, absRoot)
	log.Fatal(http.ListenAndServe(*addr, mux))
}
