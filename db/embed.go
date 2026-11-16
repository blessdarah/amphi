// Package db embeds the SQL migrations so every binary knows the schema version it was built for.
package db

import (
	"embed"
	"io/fs"
	"sort"
	"strconv"
	"strings"
)

//go:embed migrations/*.sql
var Migrations embed.FS

const MigrationsDir = "migrations"

// LatestVersion is the highest migration number embedded in this build.
func LatestVersion() int64 {
	entries, _ := fs.ReadDir(Migrations, MigrationsDir)
	var vs []int64
	for _, e := range entries {
		num, _, _ := strings.Cut(e.Name(), "_")
		if v, err := strconv.ParseInt(num, 10, 64); err == nil {
			vs = append(vs, v)
		}
	}
	if len(vs) == 0 {
		return 0
	}
	sort.Slice(vs, func(i, j int) bool { return vs[i] < vs[j] })
	return vs[len(vs)-1]
}
