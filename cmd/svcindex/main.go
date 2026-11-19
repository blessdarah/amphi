// Command svcindex writes a "service index" comment under the imports of every service file:
// each exported method of a module's Service, Admin or Directory, and who calls it from outside
// the module — the API (method and path), the web app (the route that reaches it), another module
// through an adapter or a port. `make gen-index` writes it; TestServiceIndexIsCurrent fails when
// a committed index is out of date.
//
//	go run ./cmd/svcindex          # rewrite the indexes
//	go run ./cmd/svcindex -check   # list the files that are out of date, exit 1
package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	check := flag.Bool("check", false, "report out-of-date files instead of writing them")
	flag.Parse()
	stale, err := Generate(".", !*check)
	if err != nil {
		fmt.Fprintln(os.Stderr, "svcindex:", err)
		os.Exit(2)
	}
	for _, f := range stale {
		if *check {
			fmt.Println("out of date:", f)
		} else {
			fmt.Println("wrote", f)
		}
	}
	if *check && len(stale) > 0 {
		os.Exit(1)
	}
}
