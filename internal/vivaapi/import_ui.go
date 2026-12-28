package vivaapi

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/importer"
	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// openImportDialog opens the unified import/review dialog with empty input.
func (m *model) openImportDialog() {
	m.importReviewOpen = true
	m.importText = ""
	m.importName = ""
	m.importURL = ""
	m.importLoading = false
	m.importData = nil
	m.importOpts = importer.DefaultOptions()
	m.importResult = importer.Result{}
	m.importErr = ""
	m.importAck = false
	m.importTargetMode = "new"
	m.importTargetModule = ""
	m.importModuleName = ""
}

// openImportReviewFiles picks a file and opens the review dialog with it.
func (m *model) openImportReviewFiles() {
	app.OpenFilesAsync(app.OpenFileOptions{
		Title:   "导入 OpenAPI / Postman / HAR 文件",
		Filters: []app.FileFilter{{Name: "JSON / HAR", Pattern: "*.*"}},
	}, func(refs []app.FileRef, err error) {
		if err != nil || len(refs) == 0 {
			return
		}
		ref := refs[0]
		ref.ReadAll(func(data []byte, rerr error) {
			if rerr != nil {
				msg := rerr.Error()
				m.post(func() { m.toaster.Show("读取文件失败", msg, ui.ToastError) })
				return
			}
			name := ref.Name()
			m.post(func() {
				m.importReviewOpen = true
				m.importText = ""
				m.importURL = ""
				m.importName = name
				m.importData = append([]byte(nil), data...)
				m.importOpts = importer.DefaultOptions()
				m.importErr = ""
				m.importAck = false
				m.importTargetMode = "new"
				m.importTargetModule = ""
				m.parseImportReview(name, "")
				m.notify()
			})
		})
	})
}

// importReviewInput returns the document bytes to parse from the dialog: a
// fetched/picked file, pasted text, or a URL to fetch.
func (m *model) importReviewData() []byte {
	if text := strings.TrimSpace(m.importText); text != "" {
		return []byte(m.importText)
	}
	if len(m.importData) > 0 {
		return m.importData
	}
	return nil
}

func (m *model) parseImportReview(sourceName, documentURL string) {
	data := m.importReviewData()
	if len(data) == 0 {
		m.importErr = "请粘贴要导入的内容、选择文件，或填写 Swagger URL"
		m.importResult = importer.Result{}
		return
	}
	opts := m.importOpts
	opts.DocumentURL = documentURL
	result, err := importer.ParseWithOptions(data, opts)
	if err != nil {
		m.importResult = importer.Result{}
		if pe, ok := err.(*importer.ParseError); ok {
			msg := pe.Message
			if msg == "" {
				msg = pe.Error()
			}
			m.importErr = "导入解析失败：" + msg
		} else {
			m.importErr = "导入解析失败：" + err.Error()
		}
		return
	}
	m.importResult = result
	m.importResult.Format = result.Format
	m.importErr = ""
	m.importAck = false
	if m.importTargetMode == "" {
		m.importTargetMode = "new"
	}
	if len(result.Modules) > 0 {
		m.importModuleName = result.Modules[0].Name
	} else if result.Project != nil {
		m.importModuleName = result.Project.Name
	}
}

// fetchImportURL fetches an OpenAPI/Swagger JSON document from the dialog's
// URL field (30 s timeout, 32 MB cap, at most 9 redirects) and reviews it.
func (m *model) fetchImportURL() {
	raw := strings.TrimSpace(m.importURL)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		m.importErr = "Swagger URL 无效（需要 http:// 或 https:// 地址）"
		return
	}
	m.importLoading = true
	m.importErr = ""
	go func() {
		client := &http.Client{
			Timeout: 30 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 9 {
					return errors.New("重定向次数过多")
				}
				return nil
			},
		}
		resp, err := client.Get(raw)
		var data []byte
		var errText string
		if err != nil {
			errText = err.Error()
		} else {
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				errText = "HTTP " + resp.Status
			} else {
				buf, rerr := io.ReadAll(io.LimitReader(resp.Body, importer.MaxInputBytes+1))
				if rerr != nil {
					errText = rerr.Error()
				} else if len(buf) > importer.MaxInputBytes {
					errText = "文档超过 32 MB 上限"
				} else {
					data = buf
				}
			}
		}
		m.post(func() {
			m.importLoading = false
			if errText != "" {
				m.importErr = "读取 URL 失败：" + errText
				m.notify()
				return
			}
			m.importData = data
			m.importName = raw
			m.importText = ""
			m.parseImportReview(raw, raw)
			m.notify()
		})
	}()
}

func importFormatSummary(r importer.Result) string {
	switch r.Format {
	case importer.FormatSwagger:
		return "Swagger " + r.Version
	case importer.FormatOpenAPI:
		return "OpenAPI " + r.Version
	case importer.FormatPostman:
		if r.Version != "" {
			return "Postman " + r.Version
		}
		return "Postman"
	case importer.FormatHAR:
		return "HAR " + r.Version
	case importer.FormatNativeModule:
		return "VivaAPI 模块"
	case importer.FormatProject:
		return "VivaAPI 项目"
	case importer.FormatWorkspace:
		return "VivaAPI 工作区"
	default:
		return string(r.Format)
	}
}

func importCounts(r importer.Result) (requests, folders, cases, vars int) {
	for _, mod := range r.Modules {
		for i := range mod.Items {
			it := mod.Items[i]
			switch it.Kind {
			case store.KindFolder:
				folders++
			default:
				requests++
				cases += len(it.Cases)
			}
		}
	}
	for _, env := range r.Environments {
		vars += len(env.Vars)
	}
	vars += len(r.Globals)
	return
}

// applyImportReview imports the reviewed result according to the chosen
// target: a new module or appended as a folder under an existing module.
func (m *model) applyImportReview() {
	res := m.importResult
	if m.importErr != "" || (len(res.Modules) == 0 && res.Project == nil) {
		return
	}
	if len(res.Warnings) > 0 && !m.importAck {
		m.toaster.Show("请先确认兼容性提示", "", ui.ToastWarning)
		return
	}
	proj := m.ws.ActiveProject()
	if proj == nil {
		proj = m.ws.AddProject("默认项目")
		m.ws.ActiveProjectID = proj.ID
	}
	reqCount, foldCount, cases, _ := importCounts(res)
	if res.Project != nil && m.importTargetMode == "new" && len(res.Modules) == 0 {
		// Project-shaped import falls back to the legacy project import path.
		m.importReviewOpen = false
		m.mergeImportedProject(*res.Project, res.Environments, res.Globals)
		return
	}
	if m.importTargetMode == "append" {
		target := m.ws.FindModule(m.importTargetModule)
		if target == nil {
			m.toaster.Show("请选择要追加到的模块", "", ui.ToastWarning)
			return
		}
		for _, incoming := range res.Modules {
			base := incoming
			if base.Name == "" {
				base.Name = "导入的接口"
			}
			folderID := store.NewID("fld")
			folder := store.Item{Kind: store.KindFolder, ID: folderID, Name: base.Name, Auth: &store.Auth{Type: store.AuthInherit}}
			target.Items = append(target.Items, folder)
			for i := range base.Items {
				it := base.Items[i]
				if it.ID == "" {
					it.ID = store.NewID("req")
				}
				if it.ParentID == "" {
					it.ParentID = folderID
				}
				target.Items = append(target.Items, it)
			}
		}
		m.ws.ActiveModuleID = target.ID
		m.selectedFolder = ""
	} else {
		for i := range res.Modules {
			mod := res.Modules[i]
			if mod.ID == "" || m.ws.FindModule(mod.ID) != nil {
				mod.ID = store.NewID("mod")
			}
			if i == 0 {
				if name := strings.TrimSpace(m.importModuleName); name != "" {
					mod.Name = name
				}
			}
			proj.Modules = append(proj.Modules, mod)
		}
		if len(proj.Modules) > 0 {
			m.ws.ActiveModuleID = proj.Modules[len(proj.Modules)-len(res.Modules)].ID
		}
		m.selectedFolder = ""
	}
	if len(res.Environments) > 0 || len(res.Globals) > 0 {
		m.mergeImportEnvironments(res.Environments, res.Globals)
	}
	m.importReviewOpen = false
	m.importText = ""
	m.importName = ""
	// Refresh the tree and keep the active module visible.
	m.resetRequestView()
	m.persist()
	m.notify()
	msg := fmt.Sprintf("已导入 %d 个请求、%d 个文件夹", reqCount, foldCount)
	if cases > 0 {
		msg += fmt.Sprintf("、%d 个用例", cases)
	}
	m.toaster.Show("导入成功", msg, ui.ToastSuccess)
}

func (m *model) mergeImportedProject(proj store.Project, envs []store.Environment, globals []store.Var) {
	used := map[string]bool{}
	for i := range m.ws.Projects {
		used[m.ws.Projects[i].Name] = true
	}
	name := proj.Name
	if used[name] {
		for i := 2; ; i++ {
			candidate := fmt.Sprintf("%s (%d)", proj.Name, i)
			if !used[candidate] {
				name = candidate
				break
			}
		}
	}
	proj.Name = name
	m.ws.Projects = append(m.ws.Projects, proj)
	m.ws.ActiveProjectID = proj.ID
	m.ws.ActiveModuleID = ""
	m.mergeImportEnvironments(envs, globals)
	m.ws.EnsureActiveModule()
	m.selectedFolder = ""
	m.resetRequestView()
	m.persist()
	m.toaster.Show("导入成功", fmt.Sprintf("项目「%s」已导入（%d 个模块）", proj.Name, len(proj.Modules)), ui.ToastSuccess)
}

func (m *model) mergeImportEnvironments(envs []store.Environment, globals []store.Var) {
	envNames := map[string]bool{}
	for i := range m.ws.Environments {
		envNames[m.ws.Environments[i].Name] = true
	}
	for _, e := range envs {
		if e.Name == "" || envNames[e.Name] {
			continue
		}
		envNames[e.Name] = true
		m.ws.Environments = append(m.ws.Environments, e)
	}
	globalKeys := map[string]bool{}
	for i := range m.ws.Globals {
		globalKeys[m.ws.Globals[i].Key] = true
	}
	for _, g := range globals {
		if g.Key == "" || globalKeys[g.Key] {
			continue
		}
		globalKeys[g.Key] = true
		m.ws.Globals = append(m.ws.Globals, g)
	}
}

// importReviewDialog declares the unified import/review dialog.
func (m *model) importReviewDialog(theme gfx.Theme) {
	if !m.importReviewOpen {
		return
	}
	appUI := ui.Modal(&m.importReviewOpen, "导入审查", ui.ModalSpec{Width: 680}, func() {
		ui.Column().Gap(10).FillWidth().Children(func() {
			ui.Text("支持 OpenAPI 3.0/3.1、Swagger 2.0、Postman v2.0/v2.1、HAR 1.2 与 VivaAPI 模块。导入前请核对格式、目标与兼容性提示。").FontSize(11).Muted()
			if m.importName != "" {
				ui.Text("来源：" + m.importName).FontSize(11).Mono().Muted().Ellipsis()
			}
			if ui.TextArea(&m.importText, "导入内容", "粘贴 OpenAPI / Swagger / Postman / HAR JSON").Height(90).Changed() {
				if strings.TrimSpace(m.importText) != "" {
					m.importName = ""
				}
			}
			ui.Row().Gap(8).Items(ui.Center).Children(func() {
				if ui.Button("选择文件…").Small().Outline().Clicked() {
					m.openImportReviewFiles()
				}
				ui.TextField(&m.importURL, "Swagger URL", "或填写 OpenAPI / Swagger JSON 的 URL").Grow(1).Small()
				label := "审查导入"
				if m.importLoading {
					label = "读取中…"
				}
				if ui.Button(label).Primary().Small().Disabled(m.importLoading).Clicked() {
					m.runImportReviewFromDialog()
				}
			})
			ui.Row().Gap(12).Items(ui.Center).Children(func() {
				ui.Text("OpenAPI 导入选项：").FontSize(11).Muted()
				optChanged := false
				if ui.Switch(&m.importOpts.AddHost, "添加 host").Changed() {
					optChanged = true
				}
				if ui.Switch(&m.importOpts.AddBasePath, "添加 basePath").Changed() {
					optChanged = true
				}
				if optChanged && m.hasImportDataForReview() {
					m.reparseImportReview()
				}
			})
			if m.importErr != "" {
				ui.Column().Gap(4).FillWidth().Pad(8).Radius(skin.Radius(8)).Background(theme.Danger.WithAlpha(0.1)).Children(func() {
					ui.Wrap(m.importErr).FontSize(12).Color(theme.Danger)
				})
			}
			res := m.importResult
			if m.importErr == "" && (len(res.Modules) > 0 || res.Project != nil) {
				requests, folders, cases, vars := importCounts(res)
				ui.Column().Gap(4).FillWidth().Pad(10).Radius(skin.Radius(8)).Background(theme.Muted.WithAlpha(0.35)).Children(func() {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Text("识别格式").FontSize(11).Muted().Width(64)
						ui.Text(importFormatSummary(res)).FontSize(12).Bold()
					})
					ui.Text(fmt.Sprintf("共 %d 个请求、%d 个文件夹、%d 个用例、%d 个变量", requests, folders, cases, vars)).FontSize(11).Muted()
				})
				// Target choice.
				mode := m.importTargetMode
				if mode == "" {
					mode = "new"
				}
				ui.Row().Gap(10).Items(ui.Center).Children(func() {
					ui.Text("导入目标").FontSize(12).Bold()
					ui.Choice(&mode, []string{"new", "append"}, func(v string) string {
						if v == "append" {
							return "追加到现有模块"
						}
						return "新建模块"
					}).Label("导入目标")
				})
				m.importTargetMode = mode
				if mode == "append" {
					proj := m.ws.ActiveProject()
					var ids []string
					labels := map[string]string{}
					if proj != nil {
						for _, mod := range proj.Modules {
							ids = append(ids, mod.ID)
							labels[mod.ID] = mod.Name
						}
					}
					if len(ids) == 0 {
						ui.Text("当前项目还没有模块，无法追加，请选择新建模块。").FontSize(11).Color(theme.Warning)
					} else {
						if _, ok := labels[m.importTargetModule]; !ok {
							m.importTargetModule = ids[0]
						}
						ui.Select(&m.importTargetModule, ids, func(id string) string {
							if label, ok := labels[id]; ok {
								return label
							}
							return id
						}).Width(260).Label("目标模块")
						ui.Text("导入内容会作为一个文件夹追加到所选模块下。").FontSize(11).Muted()
					}
				} else {
					ui.Row().Gap(8).Items(ui.Center).Children(func() {
						ui.Text("模块名称").FontSize(12).Muted().Width(64)
						ui.TextField(&m.importModuleName, "新模块名称", "模块名称").Width(260)
					})
				}
				if len(res.Warnings) > 0 {
					ui.Column().Gap(4).FillWidth().Pad(10).Radius(skin.Radius(8)).Background(theme.Warning.WithAlpha(0.12)).Children(func() {
						ui.Text(fmt.Sprintf("兼容性提示（%d）", len(res.Warnings))).FontSize(12).Bold().Color(theme.Warning)
						for i, w := range res.Warnings {
							ui.KeyInt(i)
							msg := w.Message
							if msg == "" {
								msg = w.Code
							}
							ui.Text("• " + msg).FontSize(11).Color(theme.Warning)
						}
						ui.Switch(&m.importAck, "我已了解以上兼容性提示")
					})
				}
			}
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.importReviewOpen = false
		}
		canConfirm := m.importErr == "" && (len(m.importResult.Modules) > 0 || m.importResult.Project != nil) &&
			(len(m.importResult.Warnings) == 0 || m.importAck) &&
			(m.importTargetMode != "append" || m.importTargetModule != "")
		if ui.Button("确认导入").Primary().Disabled(!canConfirm || m.importLoading).Clicked() {
			m.applyImportReview()
		}
	})
	_ = appUI
}

func (m *model) hasImportDataForReview() bool {
	return len(m.importReviewData()) > 0
}

func (m *model) reparseImportReview() {
	url := strings.TrimSpace(m.importURL)
	if url != "" && m.importData != nil {
		m.parseImportReview(url, url)
	} else {
		m.parseImportReview(m.importName, "")
	}
}

func (m *model) runImportReviewFromDialog() {
	if strings.TrimSpace(m.importText) == "" && strings.TrimSpace(m.importURL) != "" {
		m.fetchImportURL()
		return
	}
	if strings.TrimSpace(m.importText) != "" {
		m.importName = ""
		m.importData = nil
	}
	docURL := ""
	if strings.TrimSpace(m.importURL) != "" {
		docURL = strings.TrimSpace(m.importURL)
	}
	m.parseImportReview(m.importName, docURL)
}
