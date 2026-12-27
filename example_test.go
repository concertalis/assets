package assets_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing/fstest"

	"github.com/concertalis/assets"
)

func exampleFS() fstest.MapFS {
	return fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{
		  "_shared-abc.js": {"file":"assets/shared-abc.js"},
		  "src/main.js": {"file":"assets/main-123.js","isEntry":true,"imports":["_shared-abc.js"],"css":["assets/main-456.css"],"assets":["assets/logo-789.png"]},
		  "src/logo.png": {"file":"assets/logo-789.png"}
		}`)},
		"assets/main-123.js":   {Data: []byte("console.log('main');\n")},
		"assets/shared-abc.js": {Data: []byte("export const shared = 1;\n")},
		"assets/main-456.css":  {Data: []byte("body{color:red}\n")},
		"assets/logo-789.png":  {Data: []byte("png")},
	}
}

func ExampleNew() {
	bundle, err := assets.New(assets.Config{FS: exampleFS()})
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	entry, err := bundle.Entry("src/main.js")
	if err != nil {
		fmt.Println("error:", err)
		return
	}
	fmt.Println(entry.Script.URL)
	// Output:
	// /assets/main-123.js
}

func ExampleBundle_Lookup() {
	bundle, err := assets.New(assets.Config{FS: exampleFS()})
	if err != nil {
		panic(err)
	}
	logo, err := bundle.Lookup("src/logo.png")
	if err != nil {
		panic(err)
	}
	fmt.Println(logo.Path)
	fmt.Println(logo.URL)
	fmt.Println(strings.HasPrefix(logo.Integrity, "sha384-"))
	// Output:
	// assets/logo-789.png
	// /assets/logo-789.png
	// true
}

func ExampleBundle_Entry() {
	bundle, err := assets.New(assets.Config{FS: exampleFS()})
	if err != nil {
		panic(err)
	}
	entry, err := bundle.Entry("src/main.js")
	if err != nil {
		panic(err)
	}
	fmt.Println("script", entry.Script.URL)
	fmt.Println("style", entry.Styles[0].URL)
	fmt.Println("preload", entry.Preloads[0].URL)
	fmt.Println("asset", entry.Assets[0].URL)
	// Output:
	// script /assets/main-123.js
	// style /assets/main-456.css
	// preload /assets/shared-abc.js
	// asset /assets/logo-789.png
}

func ExampleBundle_Handler() {
	bundle, err := assets.New(assets.Config{FS: exampleFS()})
	if err != nil {
		panic(err)
	}
	handler, err := bundle.Handler(assets.HandlerOptions{})
	if err != nil {
		panic(err)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/main-123.js", nil))
	fmt.Println(rec.Code)
	fmt.Println(rec.Header().Get("Content-Type"))
	fmt.Println(rec.Header().Get("Cache-Control"))
	fmt.Println(strings.TrimSpace(rec.Body.String()))
	// Output:
	// 200
	// text/javascript; charset=utf-8
	// no-cache
	// console.log('main');
}
