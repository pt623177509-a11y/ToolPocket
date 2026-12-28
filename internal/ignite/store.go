package ignite

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"toolpocket/internal/pathportable"
)

// Service is one Spring Boot service the user can start. Everything the
// launcher needs to compile and run it, independent of IDEA.
type Service struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	ProjectDir    string            `json:"project_dir"`
	ModuleName    string            `json:"module_name"`
	ModuleDir     string            `json:"module_dir"`
	MainClass     string            `json:"main_class"`
	MavenRoot     string            `json:"maven_root"`
	MavenModule   string            `json:"maven_module"`
	Profile       string            `json:"profile"`
	JDK           string            `json:"jdk"`
	VMOptions     string            `json:"vm_options"`
	Env           string            `json:"env"`
	HealthURL     string            `json:"health_url,omitempty"` // availability probe URL; empty = the service's own /actuator/health
	Deps          []string          `json:"deps,omitempty"`       // local Maven modules installed into ~/.m2 before compiling this service
	Port          int               `json:"port"`
	CompileMode   string            `json:"compile_mode"`
	Group         string            `json:"group"`
	Groups        []string          `json:"groups,omitempty"`        // all groups; Group stays the primary group for older readers
	Folder        string            `json:"folder,omitempty"`        // primary group's folder, "" for that group's root
	GroupFolders  map[string]string `json:"group_folders,omitempty"` // folder per group; groups left out stay at the root
	FolderRestart bool              `json:"folder_restart,omitempty"`
	LastCompile   time.Time         `json:"last_compile"`
	Kind          string            `json:"kind"` // "" or "maven" for Spring Boot; "npm" for a package.json script
	NpmScript     string            `json:"npm_script"`
	NpmBin        string            `json:"npm_bin"` // npm binary for this service; "" = default
	LastPorts     []int             `json:"last_ports"`
}

func (s Service) isNPM() bool { return s.Kind == "npm" }

// normalizeDeps trims, cleans and deduplicates dependency module directories,
// keeping the user's order (they are installed in this order).
func normalizeDeps(dirs []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, raw := range dirs {
		d := strings.TrimSpace(raw)
		if d == "" {
			continue
		}
		d = filepath.Clean(d)
		if seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	return out
}

// serviceID hashes the portable module path so the same service gets the same
// ID on a computer with another user name.
func serviceID(mainClass, moduleDir string) string {
	h := sha1.Sum([]byte(mainClass + "|" + pathportable.Portable(moduleDir)))
	return "svc-" + hex.EncodeToString(h[:])[:10]
}

// legacyServiceID is the old formula that hashed the absolute module path;
// used only to recognize stored IDs that need migrating.
func legacyServiceID(mainClass, moduleDir string) string {
	h := sha1.Sum([]byte(mainClass + "|" + moduleDir))
	return "svc-" + hex.EncodeToString(h[:])[:10]
}

// normalizeServicePaths resolves the service's stored paths for the current
// user and reports whether the stored form should be rewritten portably.
func normalizeServicePaths(s *Service) bool {
	changed := false
	for _, p := range []*string{&s.ProjectDir, &s.ModuleDir, &s.MavenRoot, &s.NpmBin, &s.JDK} {
		v, c := pathportable.Normalize(*p)
		*p = v
		if c {
			changed = true
		}
	}
	if pathportable.NormalizeAll(s.Deps) {
		changed = true
	}
	return changed
}

// portableServicePaths returns a copy with user-home paths in portable form.
func portableServicePaths(s Service) Service {
	s.ProjectDir = pathportable.Portable(s.ProjectDir)
	s.ModuleDir = pathportable.Portable(s.ModuleDir)
	s.MavenRoot = pathportable.Portable(s.MavenRoot)
	s.NpmBin = pathportable.Portable(s.NpmBin)
	s.JDK = pathportable.Portable(s.JDK)
	if len(s.Deps) > 0 {
		s.Deps = pathportable.PortableAll(s.Deps)
	}
	return s
}

// rootFolderTitle is the section heading for services that are not in any
// folder; it is reserved and cannot be used as a folder name.
const rootFolderTitle = "未放入文件夹"

func normalizeFolder(name string) string {
	return strings.TrimSpace(name)
}

func validFolderName(name string) bool {
	n := normalizeFolder(name)
	return n != "" && n != rootFolderTitle
}

func projectKey(name string) string {
	if g := strings.TrimSpace(name); g != "" {
		return g
	}
	return "未分组"
}

// serviceGroupNames returns every group the service belongs to. Older service
// records only carry Group, while multi-group records also keep Groups.
func serviceGroupNames(s Service) []string {
	raw := s.Groups
	if len(raw) == 0 {
		raw = []string{s.Group}
	}
	out := make([]string, 0, len(raw))
	for _, name := range raw {
		name = projectKey(name)
		if name == "未分组" && len(raw) > 1 {
			continue
		}
		if !containsFolder(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		return []string{"未分组"}
	}
	return out
}

func serviceInGroup(s Service, name string) bool {
	name = projectKey(name)
	for _, g := range serviceGroupNames(s) {
		if g == name {
			return true
		}
	}
	return false
}

func serviceGroupsText(s Service) string {
	return strings.Join(serviceGroupNames(s), " ")
}

// folderInGroup returns the folder the service belongs to in one group. Older
// records keep only the primary group's folder in Folder; a multi-group record
// written before GroupFolders existed keeps it in the primary group and leaves
// every other group at the root.
func (s Service) folderInGroup(group string) string {
	if len(s.GroupFolders) > 0 {
		return normalizeFolder(s.GroupFolders[projectKey(group)])
	}
	return normalizeFolder(s.Folder)
}

func serviceGroupFolders(s Service) map[string]string {
	names := serviceGroupNames(s)
	out := make(map[string]string, len(names))
	if len(s.GroupFolders) > 0 {
		for _, name := range names {
			out[name] = normalizeFolder(s.GroupFolders[name])
		}
		return out
	}
	for i, name := range names {
		if len(names) == 1 || i == 0 {
			out[name] = normalizeFolder(s.Folder)
		} else {
			out[name] = ""
		}
	}
	return out
}

func applyServiceGroupFolders(s *Service, names []string, folders map[string]string) {
	if len(names) > 1 {
		s.GroupFolders = make(map[string]string, len(names))
		for _, name := range names {
			s.GroupFolders[name] = normalizeFolder(folders[name])
		}
	} else {
		s.GroupFolders = nil
	}
	if len(names) > 0 {
		s.Folder = normalizeFolder(folders[names[0]])
	}
}

// setServiceFolderInGroup changes the folder of one group only; the service's
// folder in its other groups stays as it is.
func setServiceFolderInGroup(s *Service, group, folder string) {
	group = projectKey(group)
	if !serviceInGroup(*s, group) {
		return
	}
	names := serviceGroupNames(*s)
	folders := serviceGroupFolders(*s)
	folders[group] = normalizeFolder(folder)
	applyServiceGroupFolders(s, names, folders)
}

// setServiceGroups stores all selected groups in Groups, keeping the legacy
// Group field equal to the first group. A group that is added keeps the
// service at its root; a removed group forgets only its own folder.
func setServiceGroups(s *Service, names []string) {
	oldFolders := serviceGroupFolders(*s)
	out := make([]string, 0, len(names))
	for _, name := range names {
		name = strings.TrimSpace(name)
		if name == "" || name == "未分组" {
			continue
		}
		if !containsFolder(out, name) {
			out = append(out, name)
		}
	}
	if len(out) == 0 {
		s.Group, s.Groups, s.Folder, s.GroupFolders = "", nil, "", nil
		return
	}
	s.Group = out[0]
	if len(out) > 1 {
		s.Groups = append([]string(nil), out...)
	} else {
		s.Groups = nil
	}
	folders := make(map[string]string, len(out))
	for _, name := range out {
		folders[name] = oldFolders[name]
	}
	applyServiceGroupFolders(s, out, folders)
}

func sameServicePlacement(a, b Service) bool {
	if a.Group != b.Group || a.Folder != b.Folder || len(a.Groups) != len(b.Groups) || len(a.GroupFolders) != len(b.GroupFolders) {
		return false
	}
	for i := range a.Groups {
		if a.Groups[i] != b.Groups[i] {
			return false
		}
	}
	for group, folder := range a.GroupFolders {
		if other, ok := b.GroupFolders[group]; !ok || other != folder {
			return false
		}
	}
	return true
}

func containsFolder(list []string, name string) bool {
	for _, n := range list {
		if n == name {
			return true
		}
	}
	return false
}

type serviceFile struct {
	Services []Service           `json:"services"`
	Folders  map[string][]string `json:"folders,omitempty"` // project -> folder names in order
}

func loadServiceStore(path string) ([]Service, map[string][]string, map[string]string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil, nil, false
	}
	var f serviceFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, nil, nil, false
	}
	changed := false
	origIDs := make([]string, len(f.Services))
	origModuleDirs := make([]string, len(f.Services))
	for i := range f.Services {
		s := &f.Services[i]
		origIDs[i] = s.ID
		origModuleDirs[i] = s.ModuleDir
		if normalizeServicePaths(s) {
			changed = true
		}
	}
	used := map[string]bool{}
	for _, s := range f.Services {
		used[s.ID] = true
	}
	remap := map[string]string{}
	for i := range f.Services {
		s := &f.Services[i]
		// Only IDs produced by the old path-based formula are migrated;
		// hand-written or test IDs stay as they are.
		if s.ID != legacyServiceID(s.MainClass, origModuleDirs[i]) {
			continue
		}
		newID := serviceID(s.MainClass, s.ModuleDir)
		if newID == s.ID || used[newID] {
			continue
		}
		remap[s.ID] = newID
		s.ID = newID
		used[newID] = true
		changed = true
	}
	return f.Services, f.Folders, remap, changed
}

func saveServiceStore(path string, services []Service, folders map[string][]string) error {
	if services == nil {
		services = []Service{}
	}
	stored := make([]Service, len(services))
	for i, s := range services {
		stored[i] = portableServicePaths(s)
	}
	if len(folders) == 0 {
		folders = nil
	}
	b, err := json.MarshalIndent(serviceFile{Services: stored, Folders: folders}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func loadServices(path string) []Service {
	svcs, _, _, _ := loadServiceStore(path)
	return svcs
}

func saveServices(path string, services []Service) error {
	return saveServiceStore(path, services, nil)
}
