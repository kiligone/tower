package web

import "embed"

// embeddedAssets carries the console shell, the LuCI compatibility shim and the
// unmodified LuCI page sources, so a single binary serves the whole console.
//
//go:embed all:static
var embeddedAssets embed.FS
