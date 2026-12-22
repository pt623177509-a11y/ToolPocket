package ignite

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Service is one Spring Boot service the user can start. Everything the
// launcher needs to compile and run it, independent of IDEA.
type Service struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	ProjectDir  string    `json:"project_dir"`
	ModuleName  string    `json:"module_name"`
	ModuleDir   string    `json:"module_dir"`
	MainClass   string    `json:"main_class"`
	MavenRoot   string    `json:"maven_root"`
	MavenModule string    `json:"maven_module"`
	Profile     string    `json:"profile"`
	JDK         string    `json:"jdk"`
	VMOptions   string    `json:"vm_options"`
	Env         string    `json:"env"`
	Port        int       `json:"port"`
	CompileMode string    `json:"compile_mode"`
	Group       string    `json:"group"`
	LastCompile time.Time `json:"last_compile"`
	Kind        string    `json:"kind"` // "" or "maven" for Spring Boot; "npm" for a package.json script
	NpmScript   string    `json:"npm_script"`
	NpmBin      string    `json:"npm_bin"` // npm binary for this service; "" = default
	LastPorts   []int     `json:"last_ports"`
}

func (s Service) isNPM() bool { return s.Kind == "npm" }

func serviceID(mainClass, moduleDir string) string {
	h := sha1.Sum([]byte(mainClass + "|" + moduleDir))
	return "svc-" + hex.EncodeToString(h[:])[:10]
}

type serviceFile struct {
	Services []Service `json:"services"`
}

func loadServices(path string) []Service {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var f serviceFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil
	}
	return f.Services
}

func saveServices(path string, services []Service) error {
	if services == nil {
		services = []Service{}
	}
	b, err := json.MarshalIndent(serviceFile{Services: services}, "", "  ")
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
