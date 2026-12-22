package ignite

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

type packageJSON struct {
	Scripts map[string]string `json:"scripts"`
}

// readPackageScripts returns the script names and commands of dir's
// package.json, sorted by name.
func readPackageScripts(dir string) (names []string, cmds map[string]string, err error) {
	b, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return nil, nil, err
	}
	var p packageJSON
	if err := json.Unmarshal(b, &p); err != nil {
		return nil, nil, err
	}
	cmds = map[string]string{}
	for k, v := range p.Scripts {
		names = append(names, k)
		cmds[k] = v
	}
	sort.Strings(names)
	return names, cmds, nil
}

// npmInstallNeeded decides whether svc needs `npm install` first: direct never,
// compile always, auto when node_modules is missing or package.json is newer
// than the last install.
func npmInstallNeeded(svc Service) bool {
	switch svc.CompileMode {
	case "direct":
		return false
	case "compile":
		return true
	default:
		nm := filepath.Join(svc.ModuleDir, "node_modules")
		info, err := os.Stat(nm)
		if err != nil || !info.IsDir() {
			return true
		}
		pkgInfo, err := os.Stat(filepath.Join(svc.ModuleDir, "package.json"))
		if err != nil {
			return false
		}
		marker := filepath.Join(nm, ".package-lock.json")
		for _, name := range []string{".package-lock.json", "package-lock.json"} {
			if m, err := os.Stat(filepath.Join(nm, name)); err == nil {
				marker = filepath.Join(nm, name)
				_ = m
				break
			}
		}
		mi, err := os.Stat(marker)
		if err != nil {
			return true
		}
		return pkgInfo.ModTime().After(mi.ModTime().Add(time.Second))
	}
}

// npmBinsBroken reports whether node_modules/.bin holds zero-byte regular
// files instead of the symlinks npm creates (seen when node_modules was copied
// from Windows or restored from a zip): running such a file exits 0 at once.
func npmBinsBroken(dir string) bool {
	entries, err := os.ReadDir(filepath.Join(dir, "node_modules", ".bin"))
	if err != nil {
		return false
	}
	for _, e := range entries {
		info, err := e.Info()
		if err != nil {
			continue
		}
		if info.Mode().IsRegular() && info.Size() == 0 {
			return true
		}
	}
	return false
}

// NpmOption is one npm binary the user can pick for a service.
type NpmOption struct {
	Path  string
	Label string
}

// discoverNpms lists npm binaries: nvm/node versions, Volta and system npm.
func discoverNpms() []NpmOption {
	return discoverNpmsFor(runtime.GOOS, os.Getenv, homeDir(), fileExists, exec.LookPath)
}

func discoverNpmsFor(goos string, getenv func(string) string, home string, isFile func(string) bool, lookPath func(string) (string, error)) []NpmOption {
	seen := map[string]bool{}
	var out []NpmOption
	add := func(path, label string) {
		if path == "" || !isFile(path) {
			return
		}
		key := filepath.Clean(path)
		if goos == "windows" {
			key = strings.ToLower(key)
		}
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, NpmOption{Path: path, Label: label})
	}
	for _, o := range npmCandidates(goos, getenv, home) {
		add(o.Path, o.Label)
	}
	if p, err := lookPath("npm"); err == nil {
		add(p, "当前 PATH")
	}
	return out
}

func npmCandidates(goos string, getenv func(string) string, home string) []NpmOption {
	var out []NpmOption
	add := func(path, label string) {
		if path != "" {
			out = append(out, NpmOption{Path: path, Label: label})
		}
	}
	if goos == "windows" {
		if v := strings.TrimSpace(getenv("NVM_SYMLINK")); v != "" {
			add(filepath.Join(v, "npm.cmd"), "nvm-windows")
		}
		if v := strings.TrimSpace(getenv("NVM_BIN")); v != "" {
			add(filepath.Join(v, "npm.cmd"), "nvm")
		}
		var nvmRoots []string
		if v := strings.TrimSpace(getenv("NVM_HOME")); v != "" {
			nvmRoots = append(nvmRoots, v)
		}
		if v := strings.TrimSpace(getenv("APPDATA")); v != "" {
			nvmRoots = append(nvmRoots, filepath.Join(v, "nvm"))
		}
		for _, root := range nvmRoots {
			matches, _ := filepath.Glob(filepath.Join(root, "v*", "npm.cmd"))
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				add(m, filepath.Base(filepath.Dir(m))+" (nvm)")
			}
		}
		if la := strings.TrimSpace(getenv("LocalAppData")); la != "" {
			add(filepath.Join(la, "Volta", "bin", "npm.exe"), "Volta")
			add(filepath.Join(la, "Programs", "Volta", "bin", "npm.exe"), "Volta")
			add(filepath.Join(la, "Programs", "nodejs", "npm.cmd"), "系统 npm")
		}
		if home != "" {
			add(filepath.Join(home, ".volta", "bin", "npm.exe"), "Volta")
		}
		if pf := strings.TrimSpace(getenv("ProgramFiles")); pf != "" {
			add(filepath.Join(pf, "nodejs", "npm.cmd"), "系统 npm")
		}
		if pf := strings.TrimSpace(getenv("ProgramFiles(x86)")); pf != "" {
			add(filepath.Join(pf, "nodejs", "npm.cmd"), "系统 npm")
		}
		if ad := strings.TrimSpace(getenv("APPDATA")); ad != "" {
			add(filepath.Join(ad, "npm", "npm.cmd"), "全局 npm")
		}
		return out
	}
	if v := strings.TrimSpace(getenv("NVM_BIN")); v != "" {
		add(filepath.Join(v, "npm"), "nvm")
	}
	if home != "" {
		matches, _ := filepath.Glob(filepath.Join(home, ".nvm", "versions", "node", "*", "bin", "npm"))
		sort.Sort(sort.Reverse(sort.StringSlice(matches)))
		for _, m := range matches {
			ver := filepath.Base(filepath.Dir(filepath.Dir(m)))
			add(m, ver+" (nvm)")
		}
		add(filepath.Join(home, ".volta", "bin", "npm"), "Volta")
		add(filepath.Join(home, ".local", "bin", "npm"), "本地 npm")
	}
	if goos == "darwin" {
		add("/opt/homebrew/bin/npm", "Homebrew")
	}
	add("/usr/local/bin/npm", "系统 npm")
	if goos == "linux" {
		add("/usr/bin/npm", "系统 npm")
	}
	return out
}

func (e *Engine) NPMs() []NpmOption { return e.npms }

// npmPathFor uses the npm binary chosen for svc, or the default search.
func (e *Engine) npmPathFor(svc Service) string {
	if p := strings.TrimSpace(svc.NpmBin); p != "" && fileExists(p) {
		return p
	}
	return e.npmPath()
}

// npmPath finds the npm binary, including nvm/Volta installs that are not on
// the PATH of an app started from Finder.
func (e *Engine) npmPath() string {
	return npmPathResolve(runtime.GOOS, os.Getenv, homeDir(), fileExists, exec.LookPath)
}

func npmPathResolve(goos string, getenv func(string) string, home string, isFile func(string) bool, lookPath func(string) (string, error)) string {
	for _, o := range npmCandidates(goos, getenv, home) {
		if isFile(o.Path) {
			return o.Path
		}
	}
	if p, err := lookPath("npm"); err == nil {
		return p
	}
	return "npm"
}
