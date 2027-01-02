package main

import (
	"embed"
	"io/fs"
)

// openapiJSON describes the local API of bsms serve (OpenAPI 3.1).
//
//go:embed openapi.json
var openapiJSON []byte

//go:embed web/docs web/ui
var webFS embed.FS

// docsFS is the API documentation served at /docs/, without any CDN: Redoc
// to read it, Swagger UI under /docs/try/ to call it.
var docsFS = func() fs.FS {
	sub, err := fs.Sub(webFS, "web/docs")
	if err != nil {
		panic(err)
	}
	return sub
}()

// uiFS holds the files of the home page and the dashboard: htmx, style,
// logos and templates.
var uiFS = func() fs.FS {
	sub, err := fs.Sub(webFS, "web/ui")
	if err != nil {
		panic(err)
	}
	return sub
}()

// skillMD is the agent skill installed by bsms skill install: the one of this
// very version of bsms.
//
//go:embed skills/bsms/SKILL.md
var skillMD []byte
