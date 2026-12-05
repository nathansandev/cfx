package main

import (
	"bytes"
	"fmt"
	"log"
	"os"

	"github.com/nathansandev/cfx/go"
)

func main() {
	if expected := os.Getenv("CFX_EXPECT_VERSION"); expected != "" && cfx.Version() != expected {
		log.Fatalf("CFX package version = %q, want %q", cfx.Version(), expected)
	}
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
