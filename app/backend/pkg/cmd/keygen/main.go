// Command keygen creates the development secrets under a directory (default
// ../../.secrets relative to app/backend, i.e. <repo>/.secrets). Existing files
// are kept, so it is safe to run repeatedly. Never use these in production.
//
//	go run ./pkg/cmd/keygen -dir ../../.secrets
package main

import (
	"flag"
	"fmt"
	"os"

	"slotdemo/pkg/keygen"
)

func main() {
	dir := flag.String("dir", "../../.secrets", "output directory")
	flag.Parse()
	if err := keygen.Generate(*dir, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("secrets ready in", *dir)
}
