package main

import (
	"os"

	"github.com/cangyunye/structview-go/web"
)

func main() {
	os.Exit(web.Main(os.Args[1:], os.Stdout, os.Stderr))
}
