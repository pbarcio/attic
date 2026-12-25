// Package sample is what somebody finds who looks at the demo: a few files, pictures and pages. All of it was made for this (tools/sample).
package sample

import (
	"embed"
	"io/fs"
)

//go:embed all:files
var files embed.FS

// Files has the folders "My files" and "Shared".
func Files() fs.FS { f, _ := fs.Sub(files, "files"); return f }
