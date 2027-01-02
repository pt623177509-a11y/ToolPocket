package toolbox

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
)

func bastionTag(t gfx.Theme, text string, color gfx.Color) {
	ui.Text(text).FontSize(10).
		PadSides(6, 7, 4, 7).Radius(skin.Radius(4)).
		Background(color.WithAlpha(0.14)).Color(color)
}

func bastionKV(t gfx.Theme, label, value string, color gfx.Color) {
	ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(label).Width(110).FontSize(11).Muted()
		if color.Alpha > 0 {
			ui.Text(value).FontSize(12).Color(color).Grow(1)
		} else {
			ui.Text(value).FontSize(12).Color(t.Foreground).Grow(1)
		}
	})
}

func bastionMonoKV(t gfx.Theme, label, value string) {
	ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
		ui.Text(label).Width(110).FontSize(11).Muted()
		ui.Text(value).Mono().FontSize(12).Color(t.Foreground).Grow(1)
	})
}

func bastionSection(t gfx.Theme, title string, body func()) {
	ui.Column().FillWidth().Pad(14).Radius(skin.Radius(10)).Border(1, t.Border).
		Background(t.Muted.WithAlpha(0.22)).Gap(8).Children(func() {
		ui.Text(title).FontSize(12).Bold().Color(t.Foreground)
		body()
	})
}

func (m *Model) bastionContent(t gfx.Theme) {
	m.header(t, "堡垒机连接状态", "查看 OperationsClient 的会话连接现状，以及 DBeaver 入口当前会打开哪个客户端。数据在进入工具或点击刷新时采集。")
	if runtime.GOOS != "darwin" {
		ui.Column().Grow(1).FillWidth().Items(ui.Center).Justify(ui.Center).Gap(6).Children(func() {
			ui.Text("该工具仅支持 macOS").FontSize(13).Bold().Color(t.Foreground)
			ui.Text("未找到堡垒机 shim 环境（~/.bastion_tns 与 ~/bin/bastion-shim）").FontSize(11).Muted()
		})
		return
	}
	st := m.bastion
	ui.Column().Grow(1).FillWidth().Children(func() {
		ui.Row().FillWidth().PadSides(16, 14, 10, 16).Gap(10).Items(ui.Center).Children(func() {
			ui.Text("DBeaver 入口打开").FontSize(12).Color(t.Foreground)
			if ui.Choice(&m.bastionClient, []string{clientLabelDBX, clientLabelDataGrip}, nil).Changed() {
				m.setBastionClient(m.bastionClient)
			}
			switch {
			case st.Client.Invalid:
				bastionTag(t, "client 配置无效，已回退 DBX", t.Danger)
			case !st.Client.FileExists:
				bastionTag(t, "未配置 client 文件，默认 DBX", t.MutedForeground)
			default:
				bastionTag(t, "已写入 ~/.bastion_tns/client", t.Success)
			}
			ui.Spacer()
			if !m.bastionRefreshed.IsZero() {
				ui.Text("采集于 " + m.bastionRefreshed.Format("15:04:05")).FontSize(10).Muted()
			}
			if ui.Button("初始化").Outline().XSmall().Tooltip("安装 bastion-shim 与 DBeaver 启动 stub（已有文件先备份）").Clicked() {
				m.initBastionShim()
			}
			if ui.Button("刷新").Outline().XSmall().Clicked() {
				m.refreshBastion()
			}
		})
		ui.Divider()
		if len(m.bastionInitLog) > 0 || m.bastionInitErr != "" {
			m.bastionInitSection(t)
		}
		ui.Scroll().Grow(1).FillWidth().Pad(16).Gap(12).Children(func() {
			m.bastionTargetSection(t, st)
			m.bastionOpsSection(t, st)
			m.bastionSessionsSection(t, st)
			m.bastionInjectedSection(t, st)
			m.bastionTNSSection(t, st)
			m.bastionLogSection(t, st)
		})
	})
}

// bastionInitSection shows what the last 初始化 run touched, so the user can
// see which files were installed, kept or backed up.
func (m *Model) bastionInitSection(t gfx.Theme) {
	bastionSection(t, "最近一次初始化", func() {
		if m.bastionInitErr != "" {
			ui.Text(m.bastionInitErr).FontSize(11).Color(t.Danger)
			return
		}
		for _, step := range m.bastionInitLog {
			ui.Text("· " + step).FontSize(11).Color(t.Foreground)
		}
	})
}

func (m *Model) bastionTargetSection(t gfx.Theme, st bastionStatus) {
	bastionSection(t, "DBeaver 启动目标", func() {
		// client config file.
		clientText := st.Client.Source
		clientColor := gfx.Color{}
		if st.Client.Invalid {
			clientText = fmt.Sprintf("无效值 %q → 回退 DBX", strings.TrimSpace(st.Client.Raw))
			clientColor = t.Danger
		} else if st.Client.FileExists {
			clientText = fmt.Sprintf("%s（~/.bastion_tns/client）", st.Client.Value)
		} else {
			clientText = "未配置（默认 dbx）"
		}
		bastionKV(t, "client 配置", clientText, clientColor)

		// Effective target for the next OperationsClient database session.
		var sessionTarget string
		var sessionColor gfx.Color
		if !st.Shim.StubInstalled {
			sessionTarget = "原始 DBeaver（shim 未启用）"
			if st.Shim.DBeaverInstalled {
				sessionColor = t.WarningColor()
			} else {
				sessionTarget = "原始 DBeaver（未安装？）"
				sessionColor = t.Danger
			}
		} else {
			label := clientLabel(st.Client.Value)
			installed := st.Shim.DBXInstalled
			if st.Client.Value == clientDataGrip {
				installed = st.Shim.DataGripInstalled
			}
			if installed {
				sessionTarget = fmt.Sprintf("%s（Oracle 会话；非 Oracle 走原始 DBeaver）", label)
				sessionColor = t.Success
			} else {
				sessionTarget = fmt.Sprintf("%s（未安装）", label)
				sessionColor = t.Danger
			}
		}
		bastionKV(t, "下次堡垒机会话", sessionTarget, sessionColor)

		// Effective target when the user opens DBeaver by hand.
		var manualTarget string
		var manualColor gfx.Color
		switch {
		case st.Shim.StubInstalled && st.Shim.OrigPresent:
			manualTarget = "原始 DBeaver（dbeaver.orig，手动打开不受影响）"
			manualColor = t.Success
		case st.Shim.StubInstalled:
			manualTarget = "shim 已启用但缺少 dbeaver.orig"
			manualColor = t.Danger
		case st.Shim.DBeaverInstalled:
			manualTarget = "原始 DBeaver（未启用 shim）"
			manualColor = t.WarningColor()
		default:
			manualTarget = "未安装 DBeaver"
			manualColor = t.Danger
		}
		bastionKV(t, "手动打开 DBeaver", manualTarget, manualColor)

		// Shim install state.
		shimText := ""
		shimColor := gfx.Color{}
		switch {
		case st.Shim.StubInstalled && st.Shim.ScriptPresent:
			shimText = "已启用（dbeaver stub → ~/bin/bastion-shim）"
			shimColor = t.Success
		case st.Shim.StubInstalled:
			shimText = "stub 已在，但 ~/bin/bastion-shim 缺失"
			shimColor = t.Danger
		default:
			shimText = "未启用（dbeaver 为原始二进制）"
			shimColor = t.MutedForeground
		}
		bastionKV(t, "shim 状态", shimText, shimColor)

		running := "未运行"
		if len(st.Shim.Running) > 0 {
			running = strings.Join(st.Shim.Running, "、") + " 运行中"
		}
		bastionKV(t, "客户端进程", running, gfx.Color{})
	})
}

func (m *Model) bastionOpsSection(t gfx.Theme, st bastionStatus) {
	bastionSection(t, "OperationsClient", func() {
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text("OperationsClient").Width(110).FontSize(11).Muted()
			if st.Ops.Running {
				bastionTag(t, "运行中", t.Success)
			} else {
				bastionTag(t, "未运行", t.MutedForeground)
			}
			ui.Text("gmcli 隧道").FontSize(11).Muted()
			if st.Ops.GMCliRunning {
				bastionTag(t, "运行中", t.Success)
			} else {
				bastionTag(t, "未运行", t.MutedForeground)
			}
		})
		if len(st.Ops.Accounts) == 0 {
			bastionKV(t, "登录账号", "未读到登录账号（store-conf.json）", t.MutedForeground)
			return
		}
		for i, a := range st.Ops.Accounts {
			ui.Key(fmt.Sprintf("bastion-account:%d", i))
			text := a.Username + "@" + a.Host
			if a.Port != "" {
				text += ":" + a.Port
			}
			bastionMonoKV(t, "登录账号", text)
		}
	})
}

func (m *Model) bastionSessionsSection(t gfx.Theme, st bastionStatus) {
	healthy := 0
	for _, s := range st.Sessions {
		if s.Healthy() {
			healthy++
		}
	}
	title := fmt.Sprintf("连接会话（%d 个）", len(st.Sessions))
	bastionSection(t, title, func() {
		if len(st.Sessions) == 0 {
			ui.Text("没有会话记录（~/.bastion_tns/sessions 为空）").FontSize(11).Muted()
			return
		}
		ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
			ui.Text(fmt.Sprintf("%d 个正常 · %d 个异常", healthy, len(st.Sessions)-healthy)).FontSize(11).Muted()
		})
		for _, s := range st.Sessions {
			s := s
			ui.Key("bastion-session:" + s.Account)
			issues := s.Issues()
			ui.Column().FillWidth().Gap(4).PadSides(10, 10, 8, 12).Radius(skin.Radius(8)).
				Background(t.Background.WithAlpha(0.55)).Children(func() {
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(s.Account).Mono().FontSize(12).Color(t.Foreground)
					if len(issues) == 0 {
						bastionTag(t, "正常", t.Success)
					} else {
						bastionTag(t, "异常", t.Danger)
					}
					ui.Spacer()
					if s.Malformed {
						ui.Text("无法解析记录").FontSize(10).Muted()
					} else {
						detail := fmt.Sprintf("端口 %d · PID %d · %s", s.Port, s.PID, relativeAge(st.CollectedAt, s.RecordedAt))
						ui.Text(detail).FontSize(10).Muted()
					}
				})
				if len(issues) > 0 {
					ui.Text("● " + strings.Join(issues, "；")).FontSize(10).Color(t.Danger)
				}
			})
		}
	})
}

func (m *Model) bastionInjectedSection(t gfx.Theme, st bastionStatus) {
	bastionSection(t, "最新注入 DBeaver 的会话", func() {
		inj := st.Injected
		if !inj.Present {
			ui.Text("未找到 data-sources-tns-127.0.0.1.json").FontSize(11).Muted()
			return
		}
		bastionKV(t, "账号", inj.User, gfx.Color{})
		serviceText := fmt.Sprintf("%d", inj.Port)
		if inj.Service != "" {
			serviceText += " · " + inj.Service
		}
		bastionMonoKV(t, "端口 / 服务名", serviceText)
		if inj.Provider != "" {
			bastionKV(t, "Provider", inj.Provider, gfx.Color{})
		}
		ui.Row().FillWidth().Gap(10).Items(ui.Center).Children(func() {
			ui.Text("写入时间").Width(110).FontSize(11).Muted()
			ui.Text(relativeAge(st.CollectedAt, inj.ModTime)).FontSize(12).Color(t.Foreground)
			if inj.Fresh {
				bastionTag(t, "新鲜（≤30 秒）", t.Success)
			} else {
				bastionTag(t, "已过期（>30 秒）", t.Danger)
			}
		})
	})
}

func (m *Model) bastionTNSSection(t gfx.Theme, st bastionStatus) {
	bastionSection(t, fmt.Sprintf("tnsnames.ora（%d 条）", len(st.TNS)), func() {
		if len(st.TNS) == 0 {
			ui.Text("未找到 tnsnames.ora 或文件为空").FontSize(11).Muted()
			return
		}
		for _, e := range st.TNS {
			e := e
			ui.Key("bastion-tns:" + e.Alias)
			ui.Column().FillWidth().Gap(2).Children(func() {
				ui.Row().FillWidth().Gap(8).Items(ui.Center).Children(func() {
					ui.Text(e.Alias).Mono().FontSize(11).Color(t.Foreground)
					if e.Live {
						bastionTag(t, "监听中", t.Success)
					} else {
						bastionTag(t, "无监听", t.MutedForeground)
					}
					ui.Spacer()
					ui.Text(fmt.Sprintf("端口 %d", e.Port)).FontSize(10).Muted()
				})
				if e.Service != "" {
					ui.Text("服务名 " + e.Service).Mono().FontSize(10).Muted().Ellipsis()
				}
			})
		}
	})
}

func (m *Model) bastionLogSection(t gfx.Theme, st bastionStatus) {
	bastionSection(t, "最近一次 shim 决策", func() {
		if len(st.Shim.LastDecision) == 0 {
			ui.Text("没有 shim 日志（~/Library/Logs/bastion-shim.log）").FontSize(11).Muted()
			return
		}
		ui.Column().FillWidth().Pad(10).Radius(skin.Radius(8)).Border(1, t.Border).
			Background(t.Background.WithAlpha(0.6)).Gap(2).Children(func() {
			for _, line := range st.Shim.LastDecision {
				ui.Paragraph(line, 3).Mono().FontSize(10).Color(t.MutedForeground)
			}
		})
	})
}
