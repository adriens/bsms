package main

import (
	"embed"
	"io/fs"
)

// openapiJSON describes the local API of bsms serve (OpenAPI 3.1).
//
//go:embed openapi.json
var openapiJSON []byte

//go:embed web/docs
var webFS embed.FS

// docsFS is the Swagger UI served at /docs/, without any CDN.
var docsFS = func() fs.FS {
	sub, err := fs.Sub(webFS, "web/docs")
	if err != nil {
		panic(err)
	}
	return sub
}()
