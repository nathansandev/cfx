package main

import (
	"fmt"
	"log"
	"os"

	"github.com/nathansandev/cfx/go"
)

func main() {
	if expected := os.Getenv("CFX_EXPECT_VERSION"); expected != "" && cfx.Version() != expected {
		log.Fatalf("CFX package version = %q, want %q", cfx.Version(), expected)
	}
	config, err := cfx.ParseBytes([]byte("port = 8080\n"), cfx.Options{Mode: cfx.ModeCfx})
	if err != nil {
		log.Fatal(err)
	}
	port, ok := config.Root.GetInt("port")
	if !ok {
		log.Fatal("port is missing or is not an integer")
	}
	fmt.Println(port)
}
