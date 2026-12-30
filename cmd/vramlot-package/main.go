// Command vramlot-package builds and recovers a single engineering executable.
package main

import (
	"fmt"
	"os"

	"github.com/stanimirivanov/vramlot-engineering/internal/release"
)

func main() {
	args := os.Args[1:]
	var err error
	switch {
	case len(args) == 3 && args[0] == "build":
		err = release.Build(args[1], args[2])
	case len(args) == 4 && args[0] == "unpack":
		err = release.Unpack(args[1], args[2], args[3])
	default:
		fmt.Fprintln(os.Stderr, "usage: vramlot-package build TAG NEW_DIR | unpack TRUSTED_RECORD ARCHIVE NEW_DIR")
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
