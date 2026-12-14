// Package reference bundles the factual catalogs used by reference pages.
package reference

import "embed"

//go:embed *.json
var Files embed.FS
