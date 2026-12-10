package main

import (
	"flag"
	"fmt"
	"os"
)

func main() {
	version := flag.Bool("version", false, "print the development milestone")
	flag.Parse()
	if *version {
		fmt.Println("eduoj-worker M0")
		return
	}
	fmt.Fprintln(os.Stderr, "eduoj-worker: queue processing is planned for M2a; use -version to verify the build")
	os.Exit(2)
}
