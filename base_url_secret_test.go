package assets_test

import (
	"errors"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/concertalis/assets"
)

// Startup errors are logged, so they must not repeat credentials that someone
// put into the base URL by mistake.
func TestInvalidBaseURLDoesNotRepeatSecrets(t *testing.T) {
	const secret = "s3cretPW"
	fsys := fstest.MapFS{
		".vite/manifest.json": {Data: []byte(`{"a":{"file":"a.js"}}`)},
		"a.js":                {Data: []byte("x")},
	}
	for _, base := range []string{
		"https://user:" + secret + "@cdn.example/",
		"https://user:" + secret + "@cdn.example:bad/",
		"https://user:" + secret + "%zz@cdn.example/",
		"ftp://user:" + secret + "@cdn.example/",
		"//user:" + secret + "@cdn.example/",
		"https://user:" + secret + "@cdn.example/\\",
		"https://user:" + secret + "@cdn.example/\n",
		"https://cdn.example/?token=" + secret,
		"https://cdn.example/#" + secret,
	} {
		_, err := assets.New(assets.Config{FS: fsys, BaseURL: base})
		if !errors.Is(err, assets.ErrInvalidBaseURL) {
			t.Errorf("%q: error = %v, want ErrInvalidBaseURL", base, err)
			continue
		}
		if strings.Contains(err.Error(), secret) {
			t.Errorf("error repeats the secret: %v", err)
		}
	}
	_, err := assets.New(assets.Config{FS: fsys, BaseURL: "app/"})
	if err == nil || !strings.Contains(err.Error(), `"app/"`) {
		t.Errorf("a harmless value should be named: %v", err)
	}
}
