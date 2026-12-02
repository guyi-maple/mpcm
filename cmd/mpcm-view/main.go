package main

import (
	"mpcm/internal/view"
	"os"
)

func main() { os.Exit(view.Execute(os.Args[1:], os.Stdin, os.Stdout, os.Stderr)) }
