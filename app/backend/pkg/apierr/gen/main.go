// Command gen writes the error-code catalog to codes.json, for the clients'
// tests: go generate ./apierr.
package main

import (
	"log"
	"os"

	"slotdemo/pkg/apierr"
)

func main() {
	b, err := apierr.CodesJSON()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("codes.json", b, 0o600); err != nil {
		log.Fatal(err)
	}
}
