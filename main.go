package main

import (
	"log"

	"github.com/opentalon/opentalon/pkg/plugin"
)

func main() {
	if err := plugin.Serve(&skillHandler{}); err != nil {
		log.Fatal(err)
	}
}
