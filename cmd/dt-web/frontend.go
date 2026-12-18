//go:build webui

package main

import (
	"embed"
	"io/fs"
)

// Only packaged UI files belong in the server. Never embed the entire static directory.
//
//go:embed static/app/index.html static/app/assets/*.js static/app/assets/*.css static/app/assets/*.woff2 static/app/assets/third-party-notices.txt
var bundle embed.FS

func init() {
	frontend, _ = fs.Sub(bundle, "static/app")
}
