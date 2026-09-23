package main

import (
	"bytes"
	"fmt"
	"log"

	"github.com/nathansandev/cfx/go"
)

func main() {
	document, err := cfx.Parse(bytes.NewBufferString("port = 8080\n"), cfx.Options{Mode: cfx.ModeCfx})
	if err != nil {
		log.Fatal(err)
	}
	port, ok := document.Root.GetInt("port")
	if !ok {
		log.Fatal("port is missing or is not an integer")
	}
	fmt.Println(port)
}
