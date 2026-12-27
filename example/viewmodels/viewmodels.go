// Package viewmodels holds the plain data passed to a page template.
package viewmodels

import "github.com/concertalis/assets"

// Page is the data one rendered page receives.
type Page struct {
	Logo  assets.File
	Nonce string
	Entry assets.Entry
}
