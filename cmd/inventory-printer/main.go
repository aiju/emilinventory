// Command inventory-printer is the print helper on its own: it runs next to
// the label printer, fetches print jobs from the inventory and prints them.
// It contains none of the server (no database, no web UI).
package main

import (
	"log"
	"os"

	"github.com/aiju/emilinventory/internal/printagent"
)

var version = "dev"

func main() {
	if err := printagent.Main(version, os.Args[1:]); err != nil {
		log.Fatal(err)
	}
}
