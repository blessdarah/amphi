package main

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5/pgxpool"
)

// licence stands in for provisioning: it sets which non-core modules a school bought. Newly
// licensed modules start switched off (its system administrator switches them on); modules no
// longer licensed are switched off, their data kept. With no codes it only lists them.
func licence(ctx context.Context, pool *pgxpool.Pool, slug string, codes []string) error {
	for _, c := range codes {
		if !slices.Contains(allModules, c) {
			return fmt.Errorf("%s is not a non-core module (M05 to M29)", c)
		}
	}
	slices.Sort(codes)
	codes = slices.Compact(codes)
	if len(codes) > 0 {
		tag, err := pool.Exec(ctx, `update tenants
			set licensed_modules = $2::text[],
			    enabled_modules = array(select m from unnest(enabled_modules) m where m = any($2::text[]) order by 1),
			    modules_version = modules_version + 1
			where slug = $1`, slug, codes)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return fmt.Errorf("no school %q", slug)
		}
	}
	var licensed, enabled []string
	if err := pool.QueryRow(ctx, `select licensed_modules, enabled_modules from tenants where slug = $1`, slug).
		Scan(&licensed, &enabled); err != nil {
		return fmt.Errorf("school %q: %w", slug, err)
	}
	fmt.Printf("%s (core modules M01–M04 and M30 are always on):\n", slug)
	for _, m := range allModules {
		state := "not licensed"
		switch {
		case slices.Contains(enabled, m):
			state = "on"
		case slices.Contains(licensed, m):
			state = "off"
		}
		fmt.Printf("  %s  %s\n", m, state)
	}
	fmt.Println("The API picks this up within 60 seconds (restart it to apply at once).")
	return nil
}
