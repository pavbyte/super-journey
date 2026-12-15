// Package migrations embeds only data-plane SQL for the runtime binaries.
package migrations

import (
	"embed"
	"io/fs"
)

//go:embed tenant/*.sql
var tenant embed.FS

func Tenant() fs.FS {
	sub, err := fs.Sub(tenant, "tenant")
	if err != nil {
		panic(err)
	}
	return sub
}
