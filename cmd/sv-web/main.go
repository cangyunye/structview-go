package main

import (
	"os"

	"github.com/cangyunye/structview-go/termenc"
	"github.com/cangyunye/structview-go/web"
)

func main() {
	os.Exit(web.Main(termenc.Args(os.Args[1:]), termenc.Output(os.Stdout), termenc.Output(os.Stderr)))
}
