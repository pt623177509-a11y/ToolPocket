package importer

import (
	"encoding/json"
	"errors"
	"fmt"

	"toolpocket/internal/store"
)

// ProjectFormat marks a VivaAPI project export (project modules plus the
// workspace environments/globals needed to run it).
const ProjectFormat = "vivaapi.project"

type projectFile struct {
	VivaAPI      string              `json:"vivaapi"`
	Version      int                 `json:"version"`
	Project      store.Project       `json:"project"`
	Environments []store.Environment `json:"environments,omitempty"`
	Globals      []store.Var         `json:"globals,omitempty"`
}

// ExportProject renders a project and the workspace variables as portable JSON.
// Tabs are not exported and secret values are removed from the file.
func ExportProject(p store.Project, envs []store.Environment, globals []store.Var) ([]byte, error) {
	clean := store.ScrubSecrets(&store.Workspace{
		Projects:     []store.Project{p},
		Environments: envs,
		Globals:      globals,
	})
	out := clean.Projects[0]
	out.Tabs = nil
	out.OpenTabs = nil
	out.ActiveTab = ""
	// The quick bench is scratch work of one machine; two boxes of the same
	// project would merge their benches into one on import, so it stays out.
	out.Quick = nil
	doc := projectFile{
		VivaAPI:      ProjectFormat,
		Version:      store.Version,
		Project:      out,
		Environments: clean.Environments,
		Globals:      clean.Globals,
	}
	return json.MarshalIndent(doc, "", "  ")
}

// ImportProject parses a project export, giving the project, its modules,
// items, cases and variables fresh IDs so it can be added beside existing
// projects without collisions.
func ImportProject(data []byte) (store.Project, []store.Environment, []store.Var, error) {
	var doc projectFile
	if err := json.Unmarshal(data, &doc); err != nil {
		return store.Project{}, nil, nil, fmt.Errorf("不是有效的 VivaAPI 项目 JSON: %w", err)
	}
	var p store.Project
	if doc.Project.Name != "" || len(doc.Project.Modules) > 0 {
		p = doc.Project
	} else {
		// Also accept a bare project object for convenience.
		var bare store.Project
		if err := json.Unmarshal(data, &bare); err == nil && (bare.Name != "" || len(bare.Modules) > 0) {
			p = bare
		}
	}
	if p.Name == "" && len(p.Modules) == 0 {
		return store.Project{}, nil, nil, errors.New("项目文件里没有项目数据")
	}
	if p.Name == "" {
		p.Name = "导入的项目"
	}
	p.ID = store.NewID("prj")
	p.Tabs = nil
	p.OpenTabs = nil
	p.ActiveTab = ""
	// A project file written by a newer build may carry a quick bench; the
	// bench is local scratch work and is not imported.
	p.Quick = nil
	for i := range p.Modules {
		p.Modules[i] = store.RemapModuleIDs(p.Modules[i])
	}
	envs := make([]store.Environment, 0, len(doc.Environments))
	for _, e := range doc.Environments {
		e.ID = store.NewID("env")
		for j := range e.Vars {
			e.Vars[j].ID = store.NewID("var")
		}
		envs = append(envs, e)
	}
	globals := make([]store.Var, 0, len(doc.Globals))
	for _, g := range doc.Globals {
		g.ID = store.NewID("var")
		globals = append(globals, g)
	}
	return p, envs, globals, nil
}
