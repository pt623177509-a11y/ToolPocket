package ignite

import (
	"encoding/xml"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// mavenPom is the subset of a Maven pom needed to match local projects against
// a service's declared dependencies.
type mavenPom struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
	Version    string `xml:"version"`
	Parent     struct {
		GroupID      string  `xml:"groupId"`
		ArtifactID   string  `xml:"artifactId"`
		Version      string  `xml:"version"`
		RelativePath *string `xml:"relativePath"`
	} `xml:"parent"`
	Properties           mavenProperties   `xml:"properties"`
	Dependencies         []mavenDependency `xml:"dependencies>dependency"`
	DependencyManagement []mavenDependency `xml:"dependencyManagement>dependencies>dependency"`
}

type mavenDependency struct {
	GroupID    string `xml:"groupId"`
	ArtifactID string `xml:"artifactId"`
	Version    string `xml:"version"`
	Scope      string `xml:"scope"`
}

// mavenProperties reads <properties> as a flat name/value map; encoding/xml
// cannot decode arbitrary child element names into a struct.
type mavenProperties map[string]string

func (p *mavenProperties) UnmarshalXML(d *xml.Decoder, start xml.StartElement) error {
	m := map[string]string{}
	for {
		tok, err := d.Token()
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			var value string
			if err := d.DecodeElement(&value, &t); err != nil {
				return err
			}
			m[t.Name.Local] = strings.TrimSpace(value)
		case xml.EndElement:
			if t.Name == start.Name {
				*p = m
				return nil
			}
		}
	}
}

var reMavenProperty = regexp.MustCompile(`\$\{([^{}]+)\}`)

func readMavenPom(path string) (mavenPom, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return mavenPom{}, false
	}
	var p mavenPom
	if err := xml.Unmarshal(b, &p); err != nil {
		return mavenPom{}, false
	}
	return p, true
}

// parentPomPath resolves the pom's <parent><relativePath> to a local file.
func parentPomPath(pomPath string, p mavenPom) string {
	rel := "../pom.xml"
	if p.Parent.RelativePath != nil {
		rel = strings.TrimSpace(*p.Parent.RelativePath)
		if rel == "" {
			return ""
		}
	}
	cand := filepath.Clean(filepath.Join(filepath.Dir(pomPath), filepath.FromSlash(rel)))
	if st, err := os.Stat(cand); err == nil && st.IsDir() {
		cand = filepath.Join(cand, "pom.xml")
	}
	if !fileExists(cand) {
		return ""
	}
	return cand
}

func resolveMavenProps(s string, props map[string]string) string {
	for i := 0; i < 8; i++ {
		m := reMavenProperty.FindStringSubmatch(s)
		if m == nil {
			break
		}
		v, ok := props[m[1]]
		if !ok || v == "" {
			break
		}
		s = strings.ReplaceAll(s, m[0], v)
	}
	return strings.TrimSpace(s)
}

// pomContext is one pom with its parent chain's properties and coordinates
// resolved in the same way Maven inherits them.
type pomContext struct {
	pom        mavenPom
	props      map[string]string
	groupID    string
	artifactID string
	version    string
}

func loadPomContext(path string) (pomContext, bool) {
	var chain []mavenPom
	seen := map[string]bool{}
	cur := filepath.Clean(path)
	for len(chain) < 8 && cur != "" && !seen[cur] {
		seen[cur] = true
		p, ok := readMavenPom(cur)
		if !ok {
			if len(chain) == 0 {
				return pomContext{}, false
			}
			break
		}
		chain = append(chain, p)
		if strings.TrimSpace(p.Parent.ArtifactID) == "" {
			break
		}
		cur = parentPomPath(cur, p)
	}
	if len(chain) == 0 {
		return pomContext{}, false
	}
	for i, j := 0, len(chain)-1; i < j; i, j = i+1, j-1 {
		chain[i], chain[j] = chain[j], chain[i]
	}
	props := map[string]string{}
	for _, p := range chain {
		for k, v := range p.Properties {
			props[k] = strings.TrimSpace(v)
		}
	}
	// Resolve properties that refer to other properties regardless of map order.
	for pass := 0; pass < 4; pass++ {
		for k := range props {
			props[k] = resolveMavenProps(props[k], props)
		}
	}
	leaf := chain[len(chain)-1]
	groupID := leaf.GroupID
	if strings.TrimSpace(groupID) == "" {
		groupID = leaf.Parent.GroupID
	}
	version := leaf.Version
	if strings.TrimSpace(version) == "" {
		version = leaf.Parent.Version
	}
	artifactID := leaf.ArtifactID
	for i := 0; i < 3; i++ {
		props["project.groupId"] = resolveMavenProps(groupID, props)
		props["project.artifactId"] = resolveMavenProps(artifactID, props)
		props["project.version"] = resolveMavenProps(version, props)
		props["pom.groupId"] = props["project.groupId"]
		props["pom.version"] = props["project.version"]
		props["project.parent.groupId"] = resolveMavenProps(leaf.Parent.GroupID, props)
		props["project.parent.artifactId"] = resolveMavenProps(leaf.Parent.ArtifactID, props)
		props["project.parent.version"] = resolveMavenProps(leaf.Parent.Version, props)
	}
	return pomContext{
		pom:        leaf,
		props:      props,
		groupID:    resolveMavenProps(groupID, props),
		artifactID: resolveMavenProps(artifactID, props),
		version:    resolveMavenProps(version, props),
	}, true
}

type mavenDepRef struct {
	groupID    string
	artifactID string
	version    string
}

// servicePomContexts reads every pom in the service's Maven root and returns
// those contexts plus the directories that belong to its reactor.
func servicePomContexts(svc Service) ([]pomContext, map[string]bool) {
	reactorDirs := map[string]bool{}
	if strings.TrimSpace(svc.MavenRoot) == "" {
		return nil, reactorDirs
	}
	root := filepath.Clean(svc.MavenRoot)
	var ctxs []pomContext
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root && (skipDirs[d.Name()] || strings.HasPrefix(d.Name(), ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if d.Name() != "pom.xml" {
			return nil
		}
		reactorDirs[filepath.Dir(path)] = true
		if ctx, ok := loadPomContext(path); ok {
			ctxs = append(ctxs, ctx)
		}
		return nil
	})
	return ctxs, reactorDirs
}

// serviceDependencyRefs collects the Maven dependencies declared by the
// service's reactor, resolving properties and managed versions.
func serviceDependencyRefs(ctxs []pomContext) []mavenDepRef {
	managed := map[string]string{}
	for _, ctx := range ctxs {
		for _, dm := range ctx.pom.DependencyManagement {
			g := resolveMavenProps(dm.GroupID, ctx.props)
			a := resolveMavenProps(dm.ArtifactID, ctx.props)
			v := resolveMavenProps(dm.Version, ctx.props)
			if a == "" || v == "" {
				continue
			}
			managed[g+"|"+a] = v
			managed["|"+a] = v
		}
	}
	seen := map[string]bool{}
	var out []mavenDepRef
	for _, ctx := range ctxs {
		for _, dep := range ctx.pom.Dependencies {
			scope := strings.ToLower(resolveMavenProps(dep.Scope, ctx.props))
			if scope == "test" {
				continue
			}
			a := resolveMavenProps(dep.ArtifactID, ctx.props)
			if a == "" {
				continue
			}
			g := resolveMavenProps(dep.GroupID, ctx.props)
			if g == "" {
				g = ctx.groupID
			}
			v := resolveMavenProps(dep.Version, ctx.props)
			if v == "" {
				if mv, ok := managed[g+"|"+a]; ok {
					v = mv
				} else if mv, ok := managed["|"+a]; ok {
					v = mv
				}
			}
			ref := mavenDepRef{groupID: g, artifactID: a, version: v}
			key := ref.groupID + "|" + ref.artifactID + "|" + ref.version
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, ref)
		}
	}
	return out
}

type mavenCandidate struct {
	dir   string
	coord pomContext
}

func concreteMavenCoord(s string) bool {
	return s != "" && !strings.Contains(s, "${")
}

func dependencyMatches(ref mavenDepRef, cand pomContext) bool {
	if ref.artifactID == "" || cand.artifactID == "" || ref.artifactID != cand.artifactID {
		return false
	}
	if concreteMavenCoord(ref.groupID) && concreteMavenCoord(cand.groupID) && ref.groupID != cand.groupID {
		return false
	}
	if concreteMavenCoord(ref.version) && concreteMavenCoord(cand.version) && ref.version != cand.version {
		return false
	}
	return true
}

// dependencyScanRoots lists the directories that may hold local Maven projects
// the service depends on: its IDEA project, its parent (sibling projects) and
// the configured projects root.
func (e *Engine) dependencyScanRoots(svc Service) []string {
	var roots []string
	seen := map[string]bool{}
	home, _ := os.UserHomeDir()
	add := func(raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		clean := filepath.Clean(raw)
		if seen[clean] || clean == string(filepath.Separator) {
			return
		}
		if home != "" && clean == filepath.Clean(home) {
			return
		}
		if !isDir(clean) {
			return
		}
		seen[clean] = true
		roots = append(roots, clean)
	}
	if strings.TrimSpace(svc.ProjectDir) != "" {
		add(svc.ProjectDir)
		add(filepath.Dir(svc.ProjectDir))
	}
	if strings.TrimSpace(svc.MavenRoot) != "" {
		add(filepath.Dir(svc.MavenRoot))
	}
	add(e.projectsRoot)
	return roots
}

// localMavenCandidates finds local Maven modules that do not belong to the
// service's reactor.
func (e *Engine) localMavenCandidates(svc Service, reactorDirs map[string]bool) []mavenCandidate {
	var out []mavenCandidate
	seenPom := map[string]bool{}
	for _, root := range e.dependencyScanRoots(svc) {
		rootDepth := len(strings.Split(root, string(filepath.Separator)))
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if !d.IsDir() {
				return nil
			}
			if path != root {
				name := d.Name()
				if skipDirs[name] || strings.HasPrefix(name, ".") || name == "src" {
					return fs.SkipDir
				}
				if reactorDirs[filepath.Clean(path)] {
					return fs.SkipDir
				}
				depth := len(strings.Split(path, string(filepath.Separator))) - rootDepth
				if depth > 5 {
					return fs.SkipDir
				}
			}
			pomPath := filepath.Join(path, "pom.xml")
			if !fileExists(pomPath) || seenPom[pomPath] {
				return nil
			}
			seenPom[pomPath] = true
			if ctx, ok := loadPomContext(pomPath); ok && ctx.artifactID != "" {
				out = append(out, mavenCandidate{dir: filepath.Clean(path), coord: ctx})
			}
			return nil
		})
	}
	return out
}

// autoDependencyModules matches the service's declared Maven dependencies to
// local Maven projects found next to it or under the projects root. These
// modules are installed into ~/.m2 before the service is compiled, just like
// the manually configured Deps.
func (e *Engine) autoDependencyModules(svc Service) []string {
	if svc.isNPM() || strings.TrimSpace(svc.MavenRoot) == "" {
		return nil
	}
	ctxs, reactorDirs := servicePomContexts(svc)
	refs := serviceDependencyRefs(ctxs)
	if len(refs) == 0 {
		return nil
	}
	reactor := map[string]bool{}
	for _, ctx := range ctxs {
		key := ctx.groupID + "|" + ctx.artifactID
		reactor[key] = true
	}
	var needed []mavenDepRef
	for _, ref := range refs {
		// Dependencies built by the service's own reactor are handled by
		// `mvn -pl ... -am` and need no separate install.
		if reactor[ref.groupID+"|"+ref.artifactID] {
			continue
		}
		needed = append(needed, ref)
	}
	if len(needed) == 0 {
		return nil
	}
	candidates := e.localMavenCandidates(svc, reactorDirs)
	var out []string
	seenDir := map[string]bool{}
	for _, ref := range needed {
		for _, cand := range candidates {
			if !dependencyMatches(ref, cand.coord) {
				continue
			}
			if !seenDir[cand.dir] {
				seenDir[cand.dir] = true
				out = append(out, cand.dir)
			}
			break
		}
	}
	return normalizeDeps(out)
}

// serviceDeps is the full list of local dependency modules for svc: the
// manually configured Deps first, then auto-detected ones not already listed.
func (e *Engine) serviceDeps(svc Service) []string {
	deps := normalizeDeps(svc.Deps)
	seen := map[string]bool{}
	for _, d := range deps {
		seen[d] = true
	}
	for _, d := range e.autoDependencyModules(svc) {
		if seen[d] {
			continue
		}
		seen[d] = true
		deps = append(deps, d)
	}
	return deps
}
