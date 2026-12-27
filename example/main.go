// Command example is the complete example from ADR 0001: the probe Vite build
// is embedded with //go:embed all:dist, rendered with both html/template and
// Libretto, and its files are served by the package's Handler.
package main

import (
	"crypto/rand"
	"embed"
	"encoding/base64"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net/http"

	"github.com/concertalis/assets"
	"github.com/concertalis/assets/example/viewmodels"
	"github.com/concertalis/assets/example/views"
)

// //go:embed dist would skip .vite/manifest.json; all: includes the dot dir.
//
//go:embed all:dist
var embedded embed.FS

const pageHTML = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>Assets example</title>
{{range .Entry.Styles}}<link rel="stylesheet" href="{{.URL}}" integrity="{{.Integrity}}" crossorigin="anonymous">
{{end}}{{range .Entry.Preloads}}<link rel="modulepreload" href="{{.URL}}" integrity="{{.Integrity}}" crossorigin="anonymous">
{{end}}</head>
<body>
<img src="{{.Logo.URL}}" alt="Logo">
{{if .Entry.Script.URL}}<script type="module" src="{{.Entry.Script.URL}}" integrity="{{.Entry.Script.Integrity}}" crossorigin="anonymous" nonce="{{.Nonce}}"></script>{{end}}
</body>
</html>
`

type example struct {
	adminEntry assets.Entry
	logo       assets.File
	page       *template.Template
	static     http.Handler
	mainEntry  assets.Entry
}

func newExample(fsys fs.FS, baseURL string) (*example, error) {
	b, err := assets.New(assets.Config{FS: fsys, BaseURL: baseURL})
	if err != nil {
		return nil, err
	}
	// Resolve every name the application uses at startup.
	mainEntry, err := b.Entry("src/main.js")
	if err != nil {
		return nil, err
	}
	adminEntry, err := b.Entry("src/admin.js")
	if err != nil {
		return nil, err
	}
	logo, err := b.Lookup("src/logo.png")
	if err != nil {
		return nil, err
	}
	// Handler reads and verifies each listed file once at startup; the
	// Immutable opt-in stays off so names are never guessed to be hashed.
	static, err := b.Handler(assets.HandlerOptions{})
	if err != nil {
		return nil, err
	}
	return &example{
		mainEntry:  mainEntry,
		adminEntry: adminEntry,
		logo:       logo,
		page:       template.Must(template.New("index").Parse(pageHTML)),
		static:     static,
	}, nil
}

func newNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func (e *example) newPage(entry assets.Entry) (viewmodels.Page, string, error) {
	nonce, err := newNonce()
	if err != nil {
		return viewmodels.Page{}, "", err
	}
	csp := fmt.Sprintf("default-src 'self'; script-src 'self' 'nonce-%s'; style-src 'self'; img-src 'self'; base-uri 'none'; object-src 'none'", nonce)
	return viewmodels.Page{Entry: entry, Logo: e.logo, Nonce: nonce}, csp, nil
}

func (e *example) handleHTML(w http.ResponseWriter, r *http.Request) {
	data, csp, err := e.newPage(e.mainEntry)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", csp)
	if err := e.page.Execute(w, data); err != nil {
		log.Printf("render: %v", err)
	}
}

func (e *example) handleAdmin(w http.ResponseWriter, r *http.Request) {
	data, csp, err := e.newPage(e.adminEntry)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", csp)
	if err := e.page.Execute(w, data); err != nil {
		log.Printf("render: %v", err)
	}
}

func (e *example) handleLibretto(w http.ResponseWriter, r *http.Request) {
	data, csp, err := e.newPage(e.adminEntry)
	if err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", csp)
	if err := views.RenderAssets(r.Context(), w, views.AssetsProps{Page: data}); err != nil {
		log.Printf("render: %v", err)
	}
}

func main() {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		log.Fatal(err)
	}
	app, err := newExample(dist, "/")
	if err != nil {
		log.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", app.handleHTML)
	mux.HandleFunc("GET /admin", app.handleAdmin)
	mux.HandleFunc("GET /libretto", app.handleLibretto)
	mux.Handle("/", app.static)
	//nolint:gosec // G114: loopback-only example server; production apps set timeouts.
	log.Fatal(http.ListenAndServe("127.0.0.1:8080", mux))
}
