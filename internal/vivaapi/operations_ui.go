package vivaapi

import (
	"strconv"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

func (m *model) opKindTag(theme gfx.Theme, text string) ui.Box {
	return ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(6)).Background(m.accentSoft(0.14)).Children(func() {
		ui.Text(text).FontSize(10).Bold().Color(m.accentText())
	})
}

// scriptsTab holds the pre-request and post-response sections in one scroll,
// following Reva's single 脚本 section with two editors.
func (m *model) scriptsTab(theme gfx.Theme, req *store.Request) {
	ui.Scroll().Grow(1).FillWidth().PadSides(8, 12, 10, 12).Gap(10).Children(func() {
		m.preOpsSection(theme, req)
		ui.Divider()
		m.postOpsSection(theme, req)
	})
}

func (m *model) preOpsSection(theme gfx.Theme, req *store.Request) {
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text("前置脚本").FontSize(12).Bold()
			ui.Text("发送前按顺序执行：变量设置 / 脚本（pm.variables、pm.request）").FontSize(11).Muted().Grow(1).Ellipsis()
			if ui.Button("＋ 变量设置").XSmall().Outline().Tooltip("添加变量设置步骤").Clicked() {
				req.PreOps = append(req.PreOps, store.PreOperation{
					ID: store.NewID("pre"), Kind: store.PreOpSetVar, Enabled: true,
					Vars: []store.KV{{ID: store.NewID("kv"), Enabled: true}},
				})
				m.persist()
			}
			if ui.Button("＋ 脚本").XSmall().Outline().Tooltip("添加前置脚本步骤").Clicked() {
				req.PreOps = append(req.PreOps, store.PreOperation{ID: store.NewID("pre"), Kind: store.PreOpScript, Enabled: true})
				m.persist()
			}
		})
		ui.Column().FillWidth().Gap(8).Children(func() {
			if len(req.PreOps) == 0 {
				ui.Column().Items(ui.Center).Justify(ui.Center).Gap(6).Pad(16).Children(func() {
					ui.Text("暂无前置操作").FontSize(13).Muted()
					ui.Text("可添加变量设置在发送前注入临时变量，或添加脚本修改请求头、URL").FontSize(11).Color(theme.MutedForeground)
				})
				return
			}
			for i := 0; i < len(req.PreOps); i++ {
				op := &req.PreOps[i]
				ui.Key(op.ID)
				ui.Column().Gap(6).Pad(10).Radius(skin.Radius(8)).Background(theme.Muted.WithAlpha(0.35)).Children(func() {
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if toggleCheck(theme, op.Enabled, "启用前置步骤").Tooltip("启用该步骤").Clicked() {
							op.Enabled = !op.Enabled
							m.persist()
						}
						if op.Kind == store.PreOpScript {
							m.opKindTag(theme, "脚本")
						} else {
							m.opKindTag(theme, "变量设置")
						}
						ui.Spacer()
						opID := op.ID
						m.deleteButton("pre:"+opID, "删除该步骤", func() {
							kept := req.PreOps[:0]
							for _, o := range req.PreOps {
								if o.ID != opID {
									kept = append(kept, o)
								}
							}
							req.PreOps = kept
							m.persist()
						})
					})
					switch op.Kind {
					case store.PreOpScript:
						if ui.TextArea(&op.Script, "前置脚本", "// 发送前执行，例如：\npm.variables.set(\"token\", \"abc\");\npm.request.headers.upsert(\"X-Trace\", \"1\");").Height(120).Changed() {
							m.persist()
						}
					case store.PreOpSetVar:
						m.preVarEditor(theme, &op.Vars)
					}
				})
			}
		})
	})
}

func (m *model) preVarEditor(theme gfx.Theme, vars *[]store.KV) {
	ui.Column().Gap(4).Children(func() {
		if len(*vars) == 0 {
			ui.Text("暂无变量，点击下方按钮添加").FontSize(12).Muted()
		}
		for i := 0; i < len(*vars); i++ {
			kv := &(*vars)[i]
			ui.Key(kv.ID)
			ui.Row().Gap(6).Items(ui.Center).Children(func() {
				changed := false
				if toggleCheck(theme, kv.Enabled, "启用变量").Tooltip("启用该变量").Clicked() {
					kv.Enabled = !kv.Enabled
					changed = true
				}
				keyField := ui.TextField(&kv.Key, "变量名", "变量名").Grow(1).Small()
				valueField := ui.TextField(&kv.Value, "变量值", "变量值，可引用 {{其他变量}}").Grow(1).Small()
				if keyField.Changed() || valueField.Changed() {
					changed = true
				}
				kvID := kv.ID
				m.deleteButton("opvar:"+kvID, "删除该变量", func() {
					removeKVByID(vars, kvID)
					m.persist()
				})
				if changed {
					m.persist()
				}
			})
		}
		if ui.Button("＋ 添加变量").XSmall().Ghost().Clicked() {
			*vars = append(*vars, store.KV{ID: store.NewID("kv"), Enabled: true})
			m.persist()
		}
	})
}

var extractSources = []string{"json", "header", "status", "regex"}
var extractScopes = []string{"environment", "globals", "temporary"}
var assertSubjects = []string{"status", "json", "header", "body", "responseTime"}
var assertOperators = []string{"equals", "notEquals", "contains", "notContains", "exists", "notExists", "lessThan", "greaterThan"}

func extractSourceLabel(s string) string {
	switch s {
	case "header":
		return "响应头"
	case "status":
		return "状态码"
	case "regex":
		return "响应文本正则"
	default:
		return "响应 JSON"
	}
}

func extractExpressionPlaceholder(source string) string {
	switch source {
	case "header":
		return "例如 Content-Type"
	case "regex":
		return "例如 \"token\":\"([^\"]+)\""
	case "status":
		return "无需填写"
	default:
		return "例如 data.token 或 $.data.token"
	}
}

func assertSubjectLabel(s string) string {
	switch s {
	case "json":
		return "响应 JSON"
	case "header":
		return "响应头"
	case "body":
		return "响应文本"
	case "responseTime":
		return "响应耗时"
	default:
		return "状态码"
	}
}

func (m *model) postOpsSection(theme gfx.Theme, req *store.Request) {
	ui.Column().FillWidth().Gap(8).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text("后置脚本").FontSize(12).Bold()
			ui.Text("响应后按顺序执行：断言 / 提取变量 / 脚本（pm.test、pm.response）").FontSize(11).Muted().Grow(1).Ellipsis()
			if ui.Button("＋ 断言").XSmall().Outline().Tooltip("添加断言").Clicked() {
				req.PostOps = append(req.PostOps, store.PostOperation{
					ID: store.NewID("post"), Kind: store.PostOpAssert, Enabled: true,
					Subject: "status", Operator: "equals", Expected: "200",
				})
				m.persist()
			}
			if ui.Button("＋ 提取变量").XSmall().Outline().Tooltip("添加提取变量步骤").Clicked() {
				req.PostOps = append(req.PostOps, store.PostOperation{
					ID: store.NewID("post"), Kind: store.PostOpExtract, Enabled: true,
					Source: "json", Scope: "environment",
				})
				m.persist()
			}
			if ui.Button("＋ 脚本").XSmall().Outline().Tooltip("添加后置脚本").Clicked() {
				req.PostOps = append(req.PostOps, store.PostOperation{ID: store.NewID("post"), Kind: store.PostOpScript, Enabled: true})
				m.persist()
			}
		})
		ui.Column().FillWidth().Gap(8).Children(func() {
			if len(req.PostOps) == 0 {
				ui.Column().Items(ui.Center).Justify(ui.Center).Gap(6).Pad(16).Children(func() {
					ui.Text("暂无后置操作").FontSize(13).Muted()
					ui.Text("可添加断言校验响应、提取变量保存到环境/全局，或添加后置脚本").FontSize(11).Color(theme.MutedForeground)
				})
				return
			}
			for i := 0; i < len(req.PostOps); i++ {
				op := &req.PostOps[i]
				ui.Key(op.ID)
				ui.Column().Gap(6).Pad(10).Radius(skin.Radius(8)).Background(theme.Muted.WithAlpha(0.35)).Children(func() {
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						if toggleCheck(theme, op.Enabled, "启用后置步骤").Tooltip("启用该步骤").Clicked() {
							op.Enabled = !op.Enabled
							m.persist()
						}
						kindLabel := "断言"
						switch op.Kind {
						case store.PostOpExtract:
							kindLabel = "提取变量"
						case store.PostOpScript:
							kindLabel = "脚本"
						}
						m.opKindTag(theme, kindLabel)
						if op.Kind != store.PostOpScript {
							placeholder := "名称（可选）"
							if ui.TextField(&op.Name, "步骤名称", placeholder).Grow(1).Small().Changed() {
								m.persist()
							}
						} else {
							ui.Spacer()
						}
						opID := op.ID
						m.deleteButton("post:"+opID, "删除该步骤", func() {
							kept := req.PostOps[:0]
							for _, o := range req.PostOps {
								if o.ID != opID {
									kept = append(kept, o)
								}
							}
							req.PostOps = kept
							m.persist()
						})
					})
					switch op.Kind {
					case store.PostOpAssert:
						m.assertionCard(theme, op)
					case store.PostOpExtract:
						m.extractCard(theme, op)
					case store.PostOpScript:
						if ui.TextArea(&op.Script, "后置脚本", "// 收到响应后执行，例如：\npm.test(\"状态码为 200\", function () {\n  pm.expect(pm.response.code).to.equal(200);\n});\npm.environment.set(\"token\", pm.response.json().token);").Height(130).Changed() {
							m.persist()
						}
					}
				})
			}
		})
	})
}

func (m *model) assertionCard(theme gfx.Theme, op *store.PostOperation) {
	if op.Subject == "" {
		op.Subject = "status"
	}
	if op.Operator == "" {
		op.Operator = "equals"
	}
	needValue := op.Operator != "exists" && op.Operator != "notExists"
	ui.Column().Gap(6).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			if ui.Select(&op.Subject, assertSubjects, assertSubjectLabel).Width(130).Label("断言对象").Changed() {
				m.persist()
			}
			if op.Subject == "json" || op.Subject == "header" {
				exprLabel := "JSON 路径"
				placeholder := "例如 data.token 或 $.data.token"
				if op.Subject == "header" {
					exprLabel = "响应头名称"
					placeholder = "例如 Content-Type"
				}
				if ui.TextField(&op.Expression, exprLabel, placeholder).Grow(1).Small().Changed() {
					m.persist()
				}
			} else {
				ui.Spacer()
			}
			if ui.Select(&op.Operator, assertOperators, operatorLabel).Width(120).Label("比较方式").Changed() {
				m.persist()
			}
		})
		if needValue {
			ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text("期望值").FontSize(11).Color(theme.MutedForeground).Width(48)
				placeholder := "期望值"
				if op.Subject == "responseTime" {
					placeholder = "毫秒数，例如 2000"
				}
				if ui.TextField(&op.Expected, "期望值", placeholder).Grow(1).Small().Changed() {
					m.persist()
				}
			})
		}
	})
}

func (m *model) extractCard(theme gfx.Theme, op *store.PostOperation) {
	if op.Source == "" {
		op.Source = "json"
	}
	if op.Scope == "" {
		op.Scope = "environment"
	}
	ui.Column().Gap(6).Children(func() {
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text("从").FontSize(11).Color(theme.MutedForeground)
			if ui.Select(&op.Source, extractSources, extractSourceLabel).Width(150).Label("提取来源").Changed() {
				m.persist()
			}
			if op.Source != "status" {
				if ui.TextField(&op.Expression, "提取表达式", extractExpressionPlaceholder(op.Source)).Grow(1).Small().Changed() {
					m.persist()
				}
			} else {
				ui.Spacer()
			}
		})
		ui.Row().FillWidth().Gap(6).Items(ui.Center).Children(func() {
			ui.Text("保存到").FontSize(11).Color(theme.MutedForeground)
			if ui.Select(&op.Scope, extractScopes, scopeLabel).Width(150).Label("保存到").Changed() {
				m.persist()
			}
			if ui.TextField(&op.VarName, "变量名", "例如 token").Grow(1).Small().Changed() {
				m.persist()
			}
		})
	})
}

// responseTests renders the response "测试" tab: assertions, extracted
// variables and script logs.
func (m *model) responseTests(theme gfx.Theme, run *requestRun) {
	// Long assertion names, messages and script logs wrap to the pane instead of
	// widening it, which would squeeze the sidebars when the layout solves widths.
	ui.Scroll().Grow(1).MaxWidth(m.responseMaxWidth()).PadSides(10, 14, 12, 14).Gap(12).Children(func() {
		if run.visualization != "" {
			ui.Column().Gap(6).Children(func() {
				ui.Text("可视化结果").FontSize(12).Bold()
				ui.Wrap(run.visualization).FontSize(12).Mono().MaxWidth(m.responseMaxWidth()).OverflowWrap(ui.OverflowWrapAnywhere)
			})
		}
		if len(run.assertions) > 0 {
			passed := 0
			for _, a := range run.assertions {
				if a.Passed {
					passed++
				}
			}
			headColor := theme.Success
			if passed < len(run.assertions) {
				headColor = theme.Danger
			}
			ui.Column().Gap(6).Children(func() {
				ui.Text("断言 " + strconv.Itoa(passed) + " / " + strconv.Itoa(len(run.assertions)) + " 通过").FontSize(12).Bold().Color(headColor)
				for i := range run.assertions {
					a := run.assertions[i]
					ui.Key("assert-" + strconv.Itoa(i))
					icon := "✓"
					col := theme.Success
					if !a.Passed {
						icon = "✗"
						col = theme.Danger
					}
					ui.Row().FillWidth().Gap(8).Items(ui.Start).Children(func() {
						ui.Text(icon).FontSize(12).Bold().Color(col).Width(16)
						ui.Column().Gap(2).Grow(1).Children(func() {
							ui.Wrap(a.Name).FontSize(13).OverflowWrap(ui.OverflowWrapAnywhere)
							if a.Message != "" {
								ui.Wrap(a.Message).FontSize(11).Color(col).OverflowWrap(ui.OverflowWrapAnywhere)
							}
						})
					})
				}
			})
		}
		if len(run.extracts) > 0 {
			ui.Column().Gap(6).Children(func() {
				ui.Text("提取变量").FontSize(12).Bold()
				for i := range run.extracts {
					ex := run.extracts[i]
					ui.Key("extract-" + strconv.Itoa(i))
					icon := "✓"
					col := theme.Success
					if !ex.OK {
						icon = "✗"
						col = theme.Danger
					}
					ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
						ui.Text(icon).FontSize(12).Bold().Color(col).Width(16)
						ui.Column().Gap(2).Grow(1).Children(func() {
							if ex.OK {
								ui.Text(ex.VarName + " = " + ex.Value).FontSize(12).Mono().Grow(1).Ellipsis()
							} else {
								ui.Text(ex.VarName + "（提取失败）").FontSize(12).Mono()
							}
							if ex.Message != "" {
								ui.Wrap(ex.Message).FontSize(11).Color(col).OverflowWrap(ui.OverflowWrapAnywhere)
							}
						})
						ui.Text(scopeLabel(ex.Scope)).FontSize(10).Color(theme.MutedForeground)
					})
				}
			})
		}
		if len(run.logs) > 0 || len(run.scriptErrors) > 0 {
			ui.Column().Gap(6).Children(func() {
				ui.Text("脚本日志").FontSize(12).Bold()
				for _, line := range run.logs {
					ui.Wrap(line).FontSize(12).Mono().Muted().OverflowWrap(ui.OverflowWrapAnywhere)
				}
				for _, line := range run.scriptErrors {
					ui.Wrap(line).FontSize(12).Color(theme.Danger).OverflowWrap(ui.OverflowWrapAnywhere)
				}
			})
		}
	})
}
