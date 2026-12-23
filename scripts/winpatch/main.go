// Command winpatch embeds a multi-size Windows .ico icon and version info
// resource section into a built Windows .exe using Viva's pure-Go winpkg and
// winres packages.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/vivaui/viva/tools/winpkg"
	"github.com/vivaui/viva/tools/winres"
)

func main() {
	outFlag := flag.String("out", "", "optional output exe path (defaults to replacing input exe in place)")
	flag.Parse()
	args := flag.Args()
	if len(args) < 3 {
		fmt.Fprintf(os.Stderr, "usage: winpatch [-out <out-exe>] <exe-path> <icon-png-or-ico> <product-name> [version]\n")
		os.Exit(2)
	}
	srcPath := args[0]
	iconPath := args[1]
	productName := args[2]
	version := "0.1.0"
	if len(args) >= 4 && args[3] != "" {
		version = args[3]
	}
	dstPath := srcPath
	if *outFlag != "" {
		dstPath = *outFlag
	}

	exe, err := readWithRetry(srcPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: read %s: %v\n", srcPath, err)
		os.Exit(1)
	}
	ico, _, err := winpkg.LoadIcon(iconPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: load icon %s: %v\n", iconPath, err)
		os.Exit(1)
	}
	patched, err := winres.Patch(exe, ico, winres.Info{
		Name:        productName,
		Description: productName,
		Version:     version,
		File:        filepath.Base(dstPath),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: patch %s: %v\n", srcPath, err)
		os.Exit(1)
	}
	tmp := dstPath + ".tmp"
	if err := os.WriteFile(tmp, patched, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: write %s: %v\n", tmp, err)
		os.Exit(1)
	}
	if err := replaceWithRetry(tmp, dstPath); err != nil {
		_ = os.Remove(tmp)
		fmt.Fprintf(os.Stderr, "winpatch: replace %s: %v\n", dstPath, err)
		os.Exit(1)
	}
}

func readWithRetry(path string) ([]byte, error) {
	var lastErr error
	for i := 0; i < 15; i++ {
		b, err := os.ReadFile(path)
		if err == nil {
			return b, nil
		}
		lastErr = err
		time.Sleep(200 * time.Millisecond)
	}
	return nil, lastErr
}

// replaceWithRetry handles transient Windows file locks (such as Windows
// Defender scanning a freshly built executable right after `go build`).
func replaceWithRetry(tmp, dst string) error {
	var lastErr error
	for i := 0; i < 25; i++ {
		if err := os.Rename(tmp, dst); err == nil {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(200 * time.Millisecond)
	}
	return lastErr
}
