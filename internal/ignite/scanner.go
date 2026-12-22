package ignite

import (
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ideaConfig is one <configuration> entry from an IDEA workspace or
// runConfigurations XML file.
type ideaConfig struct {
	Type   string `xml:"type,attr"`
	Name   string `xml:"name,attr"`
	Module struct {
		Name string `xml:"name,attr"`
	} `xml:"module"`
	Options []struct {
		Name  string `xml:"name,attr"`
		Value string `xml:"value,attr"`
	} `xml:"option"`
}

func (c ideaConfig) option(name string) string {
	for _, o := range c.Options {
		if o.Name == name {
			return o.Value
		}
	}
	return ""
}

// readRunConfigs parses Spring Boot run configurations from a file.
func readRunConfigs(path string) []ideaConfig {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	dec := xml.NewDecoder(f)
	var out []ideaConfig
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		se, ok := tok.(xml.StartElement)
		if !ok || se.Name.Local != "configuration" {
			continue
		}
		var typ string
		for _, a := range se.Attr {
			if a.Name.Local == "type" {
				typ = a.Value
			}
		}
		if typ != "SpringBootApplicationConfigurationType" {
			if err := dec.Skip(); err != nil {
				break
			}
			continue
		}
		var c ideaConfig
		if err := dec.DecodeElement(&c, &se); err == nil {
			out = append(out, c)
		}
	}
	return out
}

// findRunConfigs collects every Spring Boot run configuration under a project.
func findRunConfigs(projectDir string) []ideaConfig {
	var out []ideaConfig
	out = append(out, readRunConfigs(filepath.Join(projectDir, ".idea", "workspace.xml"))...)
	rcDir := filepath.Join(projectDir, ".idea", "runConfigurations")
	if entries, err := os.ReadDir(rcDir); err == nil {
		for _, e := range entries {
			if strings.HasSuffix(e.Name(), ".xml") {
				out = append(out, readRunConfigs(filepath.Join(rcDir, e.Name()))...)
			}
		}
	}
	return out
}

type pomInfo struct {
	ArtifactID string   `xml:"artifactId"`
	Packaging  string   `xml:"packaging"`
	Modules    []string `xml:"modules>module"`
}

func readPom(dir string) (pomInfo, bool) {
	b, err := os.ReadFile(filepath.Join(dir, "pom.xml"))
	if err != nil {
		return pomInfo{}, false
	}
	var p pomInfo
	if err := xml.Unmarshal(b, &p); err != nil {
		return pomInfo{}, false
	}
	return p, true
}

var skipDirs = map[string]bool{
	".git": true, ".idea": true, "target": true, "node_modules": true,
	"build": true, "dist": true, ".mvn": true,
}

// findModuleDir locates the directory of an IDEA module by its name (the
// directory name matches the module name in Maven projects).
func findModuleDir(projectDir, moduleName string) string {
	if moduleName == "" {
		return ""
	}
	base := filepath.Base(moduleName)
	var found string
	rootDepth := len(strings.Split(filepath.Clean(projectDir), string(filepath.Separator)))
	_ = filepath.WalkDir(projectDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != projectDir && skipDirs[d.Name()] {
			return fs.SkipDir
		}
		depth := len(strings.Split(path, string(filepath.Separator))) - rootDepth
		if depth > 7 {
			return fs.SkipDir
		}
		if d.Name() == base && path != projectDir && hasMarkupDir(path) {
			found = path
			return fs.SkipAll
		}
		return nil
	})
	return found
}

// hasMarkupDir is true for a Maven module directory (holds a pom.xml).
func hasMarkupDir(dir string) bool {
	return fileExists(filepath.Join(dir, "pom.xml"))
}

// findMavenRoot walks up from moduleDir to the closest aggregator pom that
// lists (directly or through nested modules) moduleDir, and returns that root
// and moduleDir's path relative to it ("" when moduleDir is the root itself).
func findMavenRoot(moduleDir, projectDir string) (root, rel string) {
	root = moduleDir
	rel = ""
	dir := moduleDir
	for {
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		if !within(parent, projectDir) {
			break
		}
		if p, ok := readPom(parent); ok {
			matched := false
			for _, m := range p.Modules {
				resolved := filepath.Clean(filepath.Join(parent, filepath.FromSlash(m)))
				if moduleDir == resolved || strings.HasPrefix(moduleDir+string(filepath.Separator), resolved+string(filepath.Separator)) {
					matched = true
					break
				}
			}
			if matched {
				root = parent
				dir = parent
				continue
			}
		}
		break
	}
	r, err := filepath.Rel(root, moduleDir)
	if err == nil && r != "." {
		rel = filepath.ToSlash(r)
	}
	return root, rel
}

func within(path, root string) bool {
	path = filepath.Clean(path)
	root = filepath.Clean(root)
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}

// discoverProjects lists IDEA projects (directories with .idea/workspace.xml)
// under root, up to depth 3.
func discoverProjects(root string) []string {
	var out []string
	clean := filepath.Clean(root)
	rootDepth := len(strings.Split(clean, string(filepath.Separator)))
	_ = filepath.WalkDir(clean, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != clean && skipDirs[d.Name()] {
			return fs.SkipDir
		}
		depth := len(strings.Split(path, string(filepath.Separator))) - rootDepth
		if depth > 3 {
			return fs.SkipDir
		}
		if fileExists(filepath.Join(path, ".idea", "workspace.xml")) {
			out = append(out, path)
			// a project's own subprojects (demo/COMM/...) are inside it already
			return nil
		}
		return nil
	})
	return out
}

// ScanProjects returns every Spring Boot service found in IDEA projects under
// root, ready to import. Services whose ID is already in existing are skipped.
func (e *Engine) ScanProjects(root string, existing map[string]bool) []Scanned {
	jdks := e.JDKs()
	var out []Scanned
	seen := map[string]bool{}
	for _, projectDir := range discoverProjects(root) {
		projectName := filepath.Base(projectDir)
		for _, cand := range scanNpmProject(projectDir, projectName) {
			id := cand.Service.ID
			if existing[id] || seen[id] {
				continue
			}
			seen[id] = true
			out = append(out, cand)
		}
		for _, rc := range findRunConfigs(projectDir) {
			mainClass := rc.option("SPRING_BOOT_MAIN_CLASS")
			moduleName := rc.Module.Name
			if mainClass == "" || moduleName == "" {
				continue
			}
			moduleDir := findModuleDir(projectDir, moduleName)
			if moduleDir == "" {
				continue
			}
			id := serviceID(mainClass, moduleDir)
			if existing[id] || seen[id] {
				continue
			}
			seen[id] = true
			root, rel := findMavenRoot(moduleDir, projectDir)
			name := rc.Name
			if name == "" {
				name = moduleName
			}
			profile := rc.option("ACTIVE_PROFILES")
			if profile == "" {
				profile = "dev"
			}
			svc := Service{
				ID:          id,
				Name:        name,
				ProjectDir:  projectDir,
				ModuleName:  moduleName,
				ModuleDir:   moduleDir,
				MainClass:   mainClass,
				MavenRoot:   root,
				MavenModule: rel,
				Profile:     profile,
				JDK:         detectProjectJDK(moduleDir, projectDir, jdks),
				VMOptions:   rc.option("VM_PARAMETERS"),
				Port:        detectSpringPort(moduleDir, profile),
				CompileMode: "auto",
				Group:       projectName,
			}
			out = append(out, Scanned{Service: svc, Project: projectName, Sub: projectName + " · " + moduleName})
		}
	}
	return out
}

// Scanned is one import candidate.
type Scanned struct {
	Service Service
	Project string
	Sub     string   // "project · module" shown muted in the import list
	Scripts []string // package.json script names for npm candidates
}

var npmSkipDirs = map[string]bool{
	"node_modules": true, "coverage": true, ".next": true, ".nuxt": true,
	".output": true, ".vite": true, "vendor": true, ".cache": true,
	"public": true, "static": true, "docs": true, "doc": true,
}

// scanNpmProject finds the frontend packages (package.json with a dev-like
// script) under an IDEA project directory.
func scanNpmProject(projectDir, projectName string) []Scanned {
	var out []Scanned
	rootDepth := len(strings.Split(filepath.Clean(projectDir), string(filepath.Separator)))
	_ = filepath.WalkDir(projectDir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() {
			return nil
		}
		if path != projectDir {
			name := d.Name()
			if skipDirs[name] || npmSkipDirs[name] || strings.HasPrefix(name, ".") {
				return fs.SkipDir
			}
		}
		depth := len(strings.Split(path, string(filepath.Separator))) - rootDepth
		if depth > 8 {
			return fs.SkipDir
		}
		if !fileExists(filepath.Join(path, "package.json")) {
			return nil
		}
		names, _, err := readPackageScripts(path)
		if err != nil {
			return nil
		}
		script := pickNpmScript(names)
		if script == "" {
			return nil
		}
		rel, err := filepath.Rel(projectDir, path)
		if err != nil {
			rel = filepath.Base(path)
		}
		svc := Service{
			ID:          serviceID("npm:"+script, path),
			Name:        filepath.Base(path) + " · " + script,
			ProjectDir:  projectDir,
			ModuleName:  filepath.Base(path),
			ModuleDir:   path,
			Kind:        "npm",
			NpmScript:   script,
			Port:        detectNpmPort(path, script),
			CompileMode: "auto",
			Group:       projectName,
		}
		out = append(out, Scanned{
			Service: svc,
			Project: projectName,
			Sub:     projectName + " · " + filepath.ToSlash(rel),
			Scripts: names,
		})
		return nil
	})
	return out
}

// pickNpmScript chooses the script to propose for a package: dev, then serve,
// then start, then any dev:/serve:/start: variant.
func pickNpmScript(names []string) string {
	has := map[string]bool{}
	for _, n := range names {
		has[n] = true
	}
	for _, want := range []string{"dev", "serve", "start"} {
		if has[want] {
			return want
		}
	}
	for _, n := range names {
		for _, pre := range []string{"dev:", "serve:", "start:"} {
			if strings.HasPrefix(n, pre) {
				return n
			}
		}
	}
	return ""
}
