// Command write saves the generated test files, so you can try pockets on them:
//
//	go run ./testdata/gen/write samples
//
// With -album N it also writes N JPEG files of 5 MB each for a speed test.
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func main() {
	album := flag.Int("album", 0, "number of 5 MB JPEG files to write")
	flag.Parse()
	if flag.NArg() != 1 {
		log.Fatal("usage: go run ./testdata/gen/write [-album N] <folder>")
	}
	dir := flag.Arg(0)
	save := func(name string, b []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			log.Fatal(err)
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		log.Fatal(err)
	}
	if *album > 0 {
		b := gen.BigJPEG(5 << 20)
		for i := range *album {
			save(fmt.Sprintf("photo-%04d.jpg", i), b)
		}
		return
	}
	for name, b := range gen.Samples() {
		save(name, b)
	}
}
