package ignite

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Service is one Spring Boot service the user can start. Everything the
// launcher needs to compile and run it, independent of IDEA.
type Service struct {
	ID            string    `json:"id"`
	Name          string    `json:"name"`
	ProjectDir    string    `json:"project_dir"`
	ModuleName    string    `json:"module_name"`
	ModuleDir     string    `json:"module_dir"`
	MainClass     string    `json:"main_class"`
	MavenRoot     string    `json:"maven_root"`
	MavenModule   string    `json:"maven_module"`
	Profile       string    `json:"profile"`
	JDK           string    `json:"jdk"`
	VMOptions     string    `json:"vm_options"`
	Env           string    `json:"env"`
	Port          int       `json:"port"`
	CompileMode   string    `json:"compile_mode"`
	Group         string    `json:"group"`
	Groups        []string  `json:"groups,omitempty"` // all groups; Group stays the primary group for older readers
	Folder        string    `json:"folder,omitempty"` // folder inside the project, "" for the project root
	FolderRestart bool      `json:"folder_restart,omitempty"`
	LastCompile   time.Time `json:"last_compile"`
	Kind          string    `json:"kind"` // "" or "maven" for Spring Boot; "npm" for a package.json script
	NpmScript     string    `json:"npm_script"`
	NpmBin        string    `json:"npm_bin"` // npm binary for this service; "" = default
	LastPorts     []int     `json:"last_ports"`
}

func (s Service) isNPM() bool { return s.Kind == "npm" }

func serviceID(mainClass, moduleDir string) string {
	h := sha1.Sum([]byte(mainClass + "|" + moduleDir))
	return "svc-" + hex.EncodeToString(h[:])[:10]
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

// setServiceGroups stores all selected groups in Groups, keeping the legacy
// Group field equal to the first group.
func setServiceGroups(s *Service, names []string) {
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
		s.Group, s.Groups = "", nil
		return
	}
	s.Group = out[0]
	if len(out) > 1 {
		s.Groups = append([]string(nil), out...)
	} else {
		s.Groups = nil
	}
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

func loadServiceStore(path string) ([]Service, map[string][]string) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, nil
	}
	var f serviceFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, nil
	}
	return f.Services, f.Folders
}

func saveServiceStore(path string, services []Service, folders map[string][]string) error {
	if services == nil {
		services = []Service{}
	}
	if len(folders) == 0 {
		folders = nil
	}
	b, err := json.MarshalIndent(serviceFile{Services: services, Folders: folders}, "", "  ")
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
	svcs, _ := loadServiceStore(path)
	return svcs
}

func saveServices(path string, services []Service) error {
	return saveServiceStore(path, services, nil)
}
