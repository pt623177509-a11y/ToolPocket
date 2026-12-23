// Command winpatch embeds a multi-size Windows .ico icon and version info
// resource section into a built Windows .exe using Viva's pure-Go winpkg and
// winres packages.
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/vivaui/viva/tools/winpkg"
	"github.com/vivaui/viva/tools/winres"
)

func main() {
	if len(os.Args) < 4 {
		fmt.Fprintf(os.Stderr, "usage: winpatch <exe-path> <icon-png-or-ico> <product-name> [version]\n")
		os.Exit(2)
	}
	exePath := os.Args[1]
	iconPath := os.Args[2]
	productName := os.Args[3]
	version := "0.1.0"
	if len(os.Args) >= 5 && os.Args[4] != "" {
		version = os.Args[4]
	}

	exe, err := os.ReadFile(exePath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: read %s: %v\n", exePath, err)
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
		File:        filepath.Base(exePath),
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: patch %s: %v\n", exePath, err)
		os.Exit(1)
	}
	tmp := exePath + ".tmp"
	if err := os.WriteFile(tmp, patched, 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "winpatch: write %s: %v\n", tmp, err)
		os.Exit(1)
	}
	if err := os.Rename(tmp, exePath); err != nil {
		_ = os.Remove(tmp)
		fmt.Fprintf(os.Stderr, "winpatch: replace %s: %v\n", exePath, err)
		os.Exit(1)
	}
}
