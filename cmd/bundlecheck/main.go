// Command bundlecheck validates a built game ZIP with the same rules the
// platform applies during upload. It is intended for CI and for admins who
// want to check a bundle before registering it.
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/example/game-platform/internal/gameversions"
)

func main() {
	maxExtract := flag.Int64("max-extract-bytes", 500<<20, "maximum uncompressed bundle size")
	maxEntries := flag.Int("max-entries", 5000, "maximum number of archive entries")
	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "usage: %s [flags] <bundle.zip>\n", os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}

	v, err := gameversions.ValidateBundle(flag.Arg(0), gameversions.Limits{
		MaxExtractBytes: *maxExtract,
		MaxEntries:      *maxEntries,
		MaxCompression:  250,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "invalid: %v\n", err)
		os.Exit(1)
	}
	if !v.Valid() {
		fmt.Fprintf(os.Stderr, "invalid bundle %s:\n", flag.Arg(0))
		for _, problem := range v.Errors {
			fmt.Fprintf(os.Stderr, "  - %s\n", problem)
		}
		os.Exit(1)
	}
	fmt.Printf("ok: %s v%s (%s), entry %s, %d files, %d uncompressed bytes\n",
		v.Manifest.Name, v.Manifest.Version, v.Manifest.GameID, v.EntryPath,
		len(v.Files), v.TotalUncompressed)
}
