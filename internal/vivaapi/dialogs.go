package vivaapi

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
	"toolpocket/internal/tray"
	"toolpocket/internal/uistyle"
)

func (m *model) dialogs(theme gfx.Theme) {
	m.inputDialog(theme)
	m.curlDialog(theme)
	m.settingsDialog(theme)
	m.envDialog(theme)
	m.authDialog(theme)
	m.urlPrefixDialog(theme)
	m.previewDialog(theme)
	m.responseCompareDialog(theme)
	m.responseFilterDialog(theme)
	m.graphQLSchemaDialog(theme)
	m.importReviewDialog(theme)
	m.quickOpenDialog(theme)
	m.cookieManagerDialog(theme)
	m.certManagerDialog(theme)
	// Confirmation sits above any dialog that asked for it.
	m.confirmDialog(theme)
}

func (m *model) inputDialog(theme gfx.Theme) {
	if !m.inputOpen {
		return
	}
	ui.Modal(&m.inputOpen, m.inputTitle, ui.ModalSpec{Width: 420}, func() {
		ui.Column().Gap(8).Children(func() {
			field := ui.TextField(&m.inputValue, "名称", "输入名称").AutoFocus()
			if field.Submitted() {
				m.submitInput()
			}
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.inputOpen = false
		}
		if ui.Button("确定").Primary().Clicked() {
			m.submitInput()
		}
	})
}

func (m *model) confirmDialog(theme gfx.Theme) {
	if !m.confirmOpen {
		return
	}
	ui.Modal(&m.confirmOpen, m.confirmTitle, ui.ModalSpec{Width: 440}, func() {
		ui.Text(m.confirmMessage).Muted()
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.confirmOpen = false
			m.confirmAction = nil
		}
		label := m.confirmLabel
		if label == "" {
			label = "确定"
		}
		if ui.Button(label).Danger().Clicked() {
			action := m.confirmAction
			m.confirmOpen = false
			m.confirmAction = nil
			if action != nil {
				action()
			}
		}
	})
}

func (m *model) curlDialog(theme gfx.Theme) {
	if !m.curlOpen {
		return
	}
	ui.Modal(&m.curlOpen, "粘贴 cURL", ui.ModalSpec{Width: 640}, func() {
		ui.Column().Gap(8).Children(func() {
			ui.Text("粘贴一条 cURL 命令，解析后会在当前模块新建一个接口。").Muted().FontSize(12)
			ui.TextArea(&m.curlText, "cURL 命令", "curl 'https://api.example.com/users' -H 'Accept: application/json'").Height(200).AutoFocus()
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.curlOpen = false
		}
		if ui.Button("解析并新建接口").Primary().Clicked() {
			m.submitCurlDialog()
		}
	})
}

func themeLabel(s string) string {
	switch s {
	case store.ThemeLight:
		return "浅色"
	case store.ThemeDark:
		return "深色"
	default:
		return "跟随系统"
	}
}

func (m *model) settingsDialog(theme gfx.Theme) {
	if !m.settingsOpen {
		return
	}
	tabs := []string{"基本", "VivaAPI", "快捷键"}
	ui.Modal(&m.settingsOpen, "设置", ui.ModalSpec{Width: 720}, func() {
		tray.SettingsWithTabs(theme, &m.settingsTab, tabs, func(tab string) {
			switch tab {
			case "基本":
				ui.Column().Gap(14).Children(func() {
					ui.Column().Gap(4).Children(func() {
						ui.Text("主题").Muted().FontSize(12)
						if ui.Select(&m.ws.Settings.Theme, []string{store.ThemeSystem, store.ThemeLight, store.ThemeDark}, themeLabel).Width(200).Label("主题").Changed() {
							m.applyTheme()
							m.persist()
						}
					})
					if m.tray != nil {
						m.tray.SkinControl(theme)
					} else {
						tray.SkinPicker(theme, m.skin(), m.isDark, func(id string) { m.setSkinID(id) })
					}
					if m.tray != nil {
						m.tray.SettingsSection(theme)
					}
				})
			case "快捷键":
				if m.tray != nil {
					m.tray.ShortcutSettings(theme)
				} else {
					ui.Text("当前运行环境暂不支持快捷键设置").Muted().FontSize(12)
				}
			default:
				m.vivaapiSettingsView(theme)
			}
		})
	}, func() {
		if ui.Button("关闭").Primary().Clicked() {
			m.settingsOpen = false
		}
	})
}

// vivaapiSettingsView declares VivaAPI's own settings controls; it is used by
// the standalone settings dialog and by ToolPocket's VivaAPI settings tab.
func (m *model) vivaapiSettingsView(theme gfx.Theme) {
	ui.Column().Gap(14).Children(func() {
		ui.Row().Gap(18).Children(func() {
			ui.Column().Gap(4).Children(func() {
				ui.Text("请求/响应布局").Muted().FontSize(12)
				layout := m.reqLayout()
				if ui.Choice(&layout, []string{"horizontal", "vertical"}, func(v string) string {
					if v == "vertical" {
						return "上下排列"
					}
					return "左右并排"
				}).Label("请求/响应布局").Changed() {
					m.setReqLayout(layout)
				}
			})
			ui.Column().Gap(4).Children(func() {
				ui.Text("默认超时（秒）").Muted().FontSize(12)
				if ui.TextField(&m.timeoutText, "默认超时（秒）", "30").Width(160).Changed() {
					m.onSettingsChanged()
				}
			})
		})
		ui.Column().Gap(4).Children(func() {
			ui.Text("默认 User-Agent").Muted().FontSize(12)
			if ui.TextField(&m.ws.Settings.UserAgent, "默认 User-Agent", "VivaAPI/1.0").Grow(1).Changed() {
				m.persist()
			}
		})
		ui.Column().Gap(8).Children(func() {
			if ui.Switch(&m.ws.Settings.FollowRedirects, "跟随重定向（3xx 自动跳转）").Changed() {
				m.persist()
			}
			if ui.Switch(&m.ws.Settings.SkipTLSVerify, "忽略 TLS 证书校验").Changed() {
				m.persist()
			}
			if ui.Switch(&m.ws.Settings.UseSystemProxy, "使用系统代理").Changed() {
				m.persist()
			}
		})
		ui.Row().Gap(14).Children(func() {
			ui.Column().Gap(4).Children(func() {
				ui.Text("历史记录保留条数").Muted().FontSize(12)
				if ui.TextField(&m.historyLimitText, "历史记录保留条数", "500").Width(160).Changed() {
					m.onSettingsChanged()
				}
			})
			ui.Column().Gap(4).Children(func() {
				ui.Text("撤销步数（默认 20，最多 200）").Muted().FontSize(12)
				if ui.TextField(&m.undoStepsText, "撤销步数", "20").Width(160).Changed() {
					m.onSettingsChanged()
				}
			})
		})
		ui.Column().Gap(6).Children(func() {
			if ui.Switch(&m.ws.Settings.ErrorInfoEnabled, "错误返回拼接（错误响应含 id 时显示查询地址）").Changed() {
				m.persist()
			}
			ui.Text("错误信息地址前缀（域名与 ID 之间）").Muted().FontSize(12)
			if ui.TextField(&m.ws.Settings.ErrorInfoPath, "错误信息地址前缀", "/error-info/query?id=").Width(260).Changed() {
				m.persist()
			}
		})
		ui.Column().Gap(6).Children(func() {
			ui.Text("数据文件").Muted().FontSize(12)
			ui.Text(m.path).FontSize(12).Mono().Muted()
		})
		ui.Row().Gap(8).Children(func() {
			if ui.Button("在 Finder 中显示").Small().Outline().Clicked() {
				m.revealDataFile()
			}
			if ui.Button("清空历史").Small().DangerOutline().Clicked() {
				if len(m.ws.History) > 0 {
					m.askConfirm("清空全部历史记录？", "清空后无法恢复。", "清空", func() { m.clearHistory() })
				}
			}
		})
	})
}

func (m *model) envDialog(theme gfx.Theme) {
	if !m.envOpen {
		return
	}
	if m.ws.FindEnvironment(m.envEditID) == nil {
		m.envEditID = m.ws.ActiveEnvID
		if m.ws.FindEnvironment(m.envEditID) == nil && len(m.ws.Environments) > 0 {
			m.envEditID = m.ws.Environments[0].ID
		}
	}
	if m.envTab != "全局变量" {
		m.envTab = "环境变量"
	}
	bounds := ui.PageBounds()
	w := bounds.Width - 120
	if w > 1200 {
		w = 1200
	}
	if w < 720 {
		w = 720
	}
	h := bounds.Height - 210
	if h > 640 {
		h = 640
	}
	if h < 360 {
		h = 360
	}
	ui.Modal(&m.envOpen, "环境管理器", ui.ModalSpec{Width: w}, func() {
		ui.Column().FillWidth().Height(h).Gap(8).Children(func() {
			tabs := ui.Tabs(&m.envTab, []string{"环境变量", "全局变量"}, nil).Line().FontSize(12).PadY(0).Gap(2)
			if tabs.Changed() {
				m.envSearch = ""
			}
			ui.Divider()
			switch m.envTab {
			case "全局变量":
				m.globalVarsTab(theme)
			default:
				m.envVarsTab(theme)
			}
		})
	}, func() {
		if ui.Button("关闭").Primary().Clicked() {
			m.envOpen = false
		}
	})
}

// isBaseURLVar reports whether a variable stores a module base URL (the
// "前置URL" in Apifox) rather than an ordinary environment variable.
func isBaseURLVar(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return strings.HasPrefix(k, "base_") || k == "baseurl"
}

// envVarsTab selects and maintains environments inline, then edits that
// environment's base URLs and ordinary variables in separate sections.
func (m *model) envVarsTab(theme gfx.Theme) {
	ui.Column().Grow(1).FillWidth().Gap(8).Children(func() {
		ids := make([]string, 0, len(m.ws.Environments))
		names := make(map[string]string, len(m.ws.Environments))
		for i := range m.ws.Environments {
			ids = append(ids, m.ws.Environments[i].ID)
			names[m.ws.Environments[i].ID] = m.ws.Environments[i].Name
		}
		selected := m.ws.FindEnvironment(m.envEditID)
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("所属环境").Muted().FontSize(12)
			sel := ui.Select(&m.envEditID, ids, func(id string) string {
				if name, ok := names[id]; ok {
					return name
				}
				return id
			}).Width(260).Label("变量所属环境")
			if sel.Changed() {
				m.envSearch = ""
			}
			if selected != nil {
				if selected.ID == m.ws.ActiveEnvID {
					ui.Row().PadSides(2, 8, 2, 8).Height(22).Radius(skin.Radius(6)).Items(ui.Center).Justify(ui.Center).
						Background(m.accentSoft(0.14)).Children(func() {
						ui.Text("当前环境").Color(m.accentText()).FontSize(11).Bold()
					})
				} else if ui.Button("设为当前").XSmall().Outline().Clicked() {
					m.ws.ActiveEnvID = selected.ID
					m.persist()
				}
			}
			ui.Spacer()
			if ui.Button("新建环境").XSmall().Outline().Clicked() {
				m.addEnvironment()
				m.envSearch = ""
			}
			if ui.Button("复制环境").XSmall().Outline().Disabled(selected == nil).Clicked() {
				m.duplicateEnvironment(m.envEditID)
			}
			if ui.Button("删除环境").XSmall().DangerOutline().Disabled(selected == nil).Clicked() {
				m.askDeleteEnvironment(m.envEditID)
			}
		})
		env := m.ws.FindEnvironment(m.envEditID)
		if env == nil {
			ui.Column().Grow(1).Items(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text("还没有环境，点击上方「新建环境」创建").Muted()
			})
			return
		}
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("环境名称").Muted().FontSize(12)
			if ui.TextField(&env.Name, "环境名称", "环境名称").Grow(1).Changed() {
				m.persist()
			}
		})
		ui.Divider()
		baseCount, envCount, enabled := 0, 0, 0
		refs := m.urlPrefixVarRefs()
		for i := range env.Vars {
			if urlPrefixVar(env.Vars[i].Key, refs) {
				baseCount++
			} else {
				envCount++
			}
			if env.Vars[i].Enabled {
				enabled++
			}
		}
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			_, _ = uistyle.ClearAction(ui.TextField(&m.envSearch, "搜索变量", "按变量名或变量值搜索").Grow(1).Small(), &m.envSearch)
			ui.Text(fmt.Sprintf("共 %d 个 · 启用 %d 个", len(env.Vars), enabled)).Muted().FontSize(11)
		})
		ui.Scroll().Grow(1).Children(func() {
			ui.Column().Gap(8).Children(func() {
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text("前置URL").FontSize(12).Bold()
					ui.Text(fmt.Sprintf("%d 个", baseCount)).Muted().FontSize(11)
					ui.Text("模块基础地址，请求 URL 通过 {{变量名}} 引用").Muted().FontSize(11).Grow(1).Ellipsis()
					if ui.Button("＋ 添加前置URL").XSmall().Outline().Clicked() {
						ui.After(func() {
							env.Vars = append(env.Vars, store.Var{ID: store.NewID("var"), Key: "base_new", Enabled: true})
							m.envSearch = ""
							m.persist()
						})
					}
				})
				m.varEditor(theme, &env.Vars, m.envSearch, "base", func() { m.persist() })
				ui.Divider()
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text("环境变量").FontSize(12).Bold()
					ui.Text(fmt.Sprintf("%d 个", envCount)).Muted().FontSize(11)
					ui.Text("普通环境变量，例如 TOKEN、TOKEN_DATE 等").Muted().FontSize(11).Grow(1).Ellipsis()
					if ui.Button("＋ 添加变量").XSmall().Outline().Clicked() {
						ui.After(func() {
							env.Vars = append(env.Vars, store.Var{ID: store.NewID("var"), Enabled: true})
							m.envSearch = ""
							m.persist()
						})
					}
				})
				m.varEditor(theme, &env.Vars, m.envSearch, "env", func() { m.persist() })
			})
		})
	})
}

// globalVarsTab edits variables shared by all environments.
func (m *model) globalVarsTab(theme gfx.Theme) {
	ui.Column().Grow(1).FillWidth().Gap(8).Children(func() {
		ui.Text("全局变量：所有环境都能引用，同名时当前环境的变量优先。").Muted().FontSize(12)
		m.envVarsToolbar(theme, &m.ws.Globals, "＋ 添加全局变量", func() { m.persist() })
		ui.Scroll().Grow(1).Children(func() {
			m.varEditor(theme, &m.ws.Globals, m.envSearch, "", func() { m.persist() })
		})
	})
}

// envVarsToolbar shows the variable count, search box and add button above the
// variable editor; keeping it outside the scroll means adding stays reachable
// even when an environment has dozens of variables.
func (m *model) envVarsToolbar(theme gfx.Theme, vars *[]store.Var, addLabel string, onChange func()) {
	enabled := 0
	for i := range *vars {
		if (*vars)[i].Enabled {
			enabled++
		}
	}
	ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
		_, _ = uistyle.ClearAction(ui.TextField(&m.envSearch, "搜索变量", "按变量名或变量值搜索").Grow(1).Small(), &m.envSearch)
		ui.Text(fmt.Sprintf("共 %d 个 · 启用 %d 个", len(*vars), enabled)).Muted().FontSize(11)
		if ui.Button(addLabel).Small().Outline().Clicked() {
			*vars = append(*vars, store.Var{ID: store.NewID("var"), Enabled: true})
			m.envSearch = ""
			if onChange != nil {
				onChange()
			}
		}
	})
}

// modulesUsingBaseURL returns the modules whose effective URL prefix is key.
func (m *model) modulesUsingBaseURL(key string) []string {
	key = strings.TrimSpace(key)
	if key == "" {
		return nil
	}
	var names []string
	for pi := range m.ws.Projects {
		for _, mod := range m.ws.Projects[pi].ModulesWithQuick() {
			if mod.URLPrefix == key {
				names = append(names, mod.Name)
				continue
			}
			if mod.URLPrefix == "" || mod.URLPrefix == store.URLPrefixInherit {
				if name, _ := m.dominantModuleURLPrefix(mod); name == key {
					names = append(names, mod.Name)
				}
			}
		}
	}
	return names
}

func (m *model) varEditor(theme gfx.Theme, vars *[]store.Var, filter, section string, onChange func()) {
	q := strings.ToLower(strings.TrimSpace(filter))
	refs := m.urlPrefixVarRefs()
	ui.Column().Gap(2).Children(func() {
		muted := theme.MutedForeground
		ui.Row().FillWidth().Gap(6).Items(ui.Center).PadSides(4, 8, 4, 8).Background(theme.Muted.WithAlpha(0.45)).Radius(skin.Radius(4)).Children(func() {
			ui.Text("启用").FontSize(10).Color(muted).Width(24).TextCenter()
			ui.Text("变量名").FontSize(11).Color(muted).Width(220)
			ui.Text("变量值").FontSize(11).Color(muted).Grow(1)
			if section == "base" {
				ui.Text("使用模块").FontSize(11).Color(muted).Width(180)
			}
			ui.Text("保密").FontSize(11).Color(muted).Width(38).TextCenter()
			ui.Text("操作").FontSize(11).Color(muted).Width(40).TextCenter()
		})
		shown, total := 0, 0
		for i := 0; i < len(*vars); i++ {
			v := &(*vars)[i]
			isBase := urlPrefixVar(v.Key, refs)
			if section == "base" && !isBase {
				continue
			}
			if section == "env" && isBase {
				continue
			}
			total++
			if q != "" &&
				!strings.Contains(strings.ToLower(v.Key), q) &&
				!strings.Contains(strings.ToLower(v.Value), q) {
				continue
			}
			shown++
			ui.Key(v.ID)
			varID := v.ID
			rowBg := gfx.Color{}
			if shown%2 == 0 {
				rowBg = theme.Muted.WithAlpha(0.25)
			}
			ui.Row().FillWidth().Gap(6).Items(ui.Center).PadSides(4, 8, 4, 8).Radius(skin.Radius(6)).Background(rowBg).Children(func() {
				changed := false
				ui.Row().Width(24).Justify(ui.Center).Children(func() {
					if toggleCheck(theme, v.Enabled, "变量启用").Tooltip("启用该变量").Clicked() {
						v.Enabled = !v.Enabled
						changed = true
					}
				})
				keyField := ui.TextField(&v.Key, "变量名", "变量名，例如 baseUrl").Width(220).Small()
				valField := ui.TextField(&v.Value, "变量值", "变量值").Grow(1).Small()
				if v.Secret {
					valField = valField.Secure()
				}
				if keyField.Changed() || valField.Changed() {
					changed = true
				}
				if section == "base" {
					usedName := "未使用"
					usedColor := theme.MutedForeground
					if names := m.modulesUsingBaseURL(v.Key); len(names) > 0 {
						usedName = strings.Join(names, "、")
						usedColor = theme.Foreground
					}
					ui.Text(usedName).FontSize(11).Color(usedColor).Width(180).Ellipsis()
				}
				if toggleChip(theme, v.Secret, "变量保密", "保密").Tooltip("值存入系统钥匙串，不写入工作区文件").Clicked() {
					v.Secret = !v.Secret
					changed = true
				}
				m.deleteButton("var:"+varID, "删除这一行", func() {
					removeVarByID(vars, varID)
					if onChange != nil {
						onChange()
					}
				})
				if changed {
					if onChange != nil {
						onChange()
					}
				}
			})
		}
		if total == 0 {
			empty := "暂无变量，点击上方按钮添加"
			if section == "base" {
				empty = "暂无前置URL，点击上方「添加前置URL」"
			} else if section == "env" {
				empty = "暂无环境变量，点击上方「添加变量」"
			}
			ui.Text(empty).Muted().FontSize(12).Pad(8)
		} else if shown == 0 {
			ui.Text("没有匹配的变量").Muted().FontSize(12).Pad(8)
		}
	})
}

// openModuleURLPrefixDialog opens the URL prefix setting of a module.
func (m *model) openModuleURLPrefixDialog(moduleID string) {
	mod := m.ws.FindModule(moduleID)
	if mod == nil {
		return
	}
	draft := mod.URLPrefix
	if draft == "" || draft == store.URLPrefixInherit {
		// 未配置时按模块中接口使用最多的前置URL给出建议。
		if name, _ := m.dominantModuleURLPrefix(mod); name != "" {
			draft = name
		} else {
			draft = store.URLPrefixNone
		}
	}
	m.urlPrefixOpen = true
	m.urlPrefixModuleID = moduleID
	m.urlPrefixDraft = draft
}

// urlPrefixDialog edits the module-level URL prefix variable. Folders and
// interfaces inherit it unless they choose another prefix or disable it.
func (m *model) urlPrefixDialog(theme gfx.Theme) {
	if !m.urlPrefixOpen {
		return
	}
	mod := m.ws.FindModule(m.urlPrefixModuleID)
	if mod == nil {
		m.urlPrefixOpen = false
		return
	}
	values, labelFn := m.urlPrefixChoices(false, m.urlPrefixDraft)
	if !containsString(values, m.urlPrefixDraft) {
		m.urlPrefixDraft = store.URLPrefixNone
	}
	ui.Modal(&m.urlPrefixOpen, "前置URL设置 · "+mod.Name, ui.ModalSpec{Width: 520}, func() {
		ui.Column().Gap(12).Children(func() {
			ui.Paragraph("模块下的文件夹和接口使用相对地址（不以 http:// 或 https:// 开头）时，会自动拼上这里选择的前置URL；文件夹和接口也可以单独覆盖或选择继承上级。前置URL 变量在环境管理器的「前置URL」中维护。", 5).Muted().FontSize(12)
			if name, count := m.dominantModuleURLPrefix(mod); name != "" {
				ui.Text(fmt.Sprintf("模块中接口使用最多的前置URL是 {{%s}}（%d 个接口）%s", name, count, map[bool]string{true: "，已自动选择", false: ""}[mod.URLPrefix == ""])).FontSize(11).Color(theme.MutedForeground)
			}
			ui.Column().Gap(4).Children(func() {
				ui.Text("前置URL").Muted().FontSize(12)
				ui.Select(&m.urlPrefixDraft, values, labelFn).Width(320).Label("模块前置URL")
			})
			m.urlPrefixSummary(theme, mod, &store.Item{ID: mod.ID})
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.urlPrefixOpen = false
		}
		if ui.Button("保存").Primary().Clicked() {
			if target := m.ws.FindModule(m.urlPrefixModuleID); target != nil {
				if m.urlPrefixDraft == store.URLPrefixNone {
					target.URLPrefix = store.URLPrefixNone
				} else {
					target.URLPrefix = m.urlPrefixDraft
				}
				m.alignModuleURLPrefixes(target)
				m.toaster.Show("前置URL已保存", "模块「"+target.Name+"」", ui.ToastSuccess)
			}
			m.urlPrefixOpen = false
			m.urlEditKey = ""
			m.persist()
			m.notify()
		}
	})
}

// authDialog edits the authentication configured on a module or a folder.
func (m *model) authDialog(theme gfx.Theme) {
	if !m.authEditorOpen {
		return
	}
	desc := "模块下的文件夹和接口在认证类型选择「继承上级」时使用这里的认证配置。字段里可以输入 {{变量}}，也可以点「变量」选择环境变量。"
	opts := moduleAuthTypes
	if m.authEditorKind == "folder" {
		desc = "文件夹内的接口在认证类型选择「继承上级」时使用这里的配置；文件夹选择「继承上级」则沿用所属模块的认证。字段里可以输入 {{变量}}，也可以点「变量」选择环境变量。"
		opts = folderAuthTypes
	}
	ui.Modal(&m.authEditorOpen, m.authEditorTitle, ui.ModalSpec{Width: 580}, func() {
		ui.Scroll().Height(360).Children(func() {
			ui.Column().Gap(12).Children(func() {
				ui.Paragraph(desc, 4).Muted().FontSize(12)
				ui.Column().Gap(4).Children(func() {
					ui.Text("认证类型").Muted().FontSize(12)
					if ui.Select(&m.authDraft.Type, opts, authTypeLabel).Width(240).Label("认证类型").Changed() {
						// The draft keeps its field values when switching types.
					}
				})
				switch m.authDraft.Type {
				case store.AuthInherit:
					ui.Text("继承上级（模块）的认证配置。").FontSize(12).Muted()
				case store.AuthNone:
					if m.authEditorKind == "module" {
						ui.Text("该模块不使用认证；继承它的接口与文件夹发送时不带认证。").FontSize(12).Muted()
					} else {
						ui.Text("该文件夹不使用认证（覆盖上级配置）。").FontSize(12).Muted()
					}
				default:
					m.authFields(theme, &m.authDraft, "dlg", nil)
				}
			})
		})
	}, func() {
		if ui.Button("取消").Outline().Clicked() {
			m.authEditorOpen = false
		}
		if ui.Button("保存").Primary().Clicked() {
			m.saveAuthDialog()
		}
	})
}
