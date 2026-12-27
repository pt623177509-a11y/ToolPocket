package vivaapi

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"

	"toolpocket/internal/skin"
	"toolpocket/internal/store"
)

// folderEditor is the main-area edit page opened by clicking a folder in the
// interface tree. It edits the folder's name, URL prefix setting and auth.
func (m *model) folderEditor(theme gfx.Theme, mod *store.Module, folder *store.Item) {
	ui.Column().Fill().Children(func() {
		ui.Row().FillWidth().PadSides(10, 14, 10, 14).Gap(8).Items(ui.Center).Children(func() {
			ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(4)).Background(m.accentSoft(0.14)).Children(func() {
				ui.Text("文件夹").FontSize(10).Bold().Color(m.accentText())
			})
			ui.Text(folder.Name).FontSize(15).Bold().Grow(1).Ellipsis()
			ui.Text("模块「" + mod.Name + "」").FontSize(11).Color(theme.MutedForeground).Ellipsis()
		})
		ui.Divider()
		ui.Scroll().Grow(1).PadSides(12, 16, 16, 16).Children(func() {
			ui.Column().Gap(16).Children(func() {
				ui.Column().Gap(5).Children(func() {
					ui.Text("文件夹名称").FontSize(12).Color(theme.MutedForeground)
					nameField := ui.TextField(&folder.Name, "文件夹名称", "输入文件夹名称").FillWidth()
					if nameField.Changed() {
						m.persist()
					}
				})
				m.urlPrefixSelector(theme, mod, folder, "前置URL", func() {
					m.urlEditKey = ""
					m.persist()
					m.notify()
				})
				m.folderAuthEditor(theme, mod, folder)
			})
		})
	})
}

// folderAuthEditor edits the folder's own authentication setting in place; the
// 继承上级 option follows the parent folder or module authentication.
func (m *model) folderAuthEditor(theme gfx.Theme, mod *store.Module, folder *store.Item) {
	if folder.Auth == nil {
		folder.Auth = &store.Auth{Type: store.AuthInherit}
	}
	if folder.Auth.Type == "" {
		folder.Auth.Type = store.AuthInherit
	}
	ui.Column().Gap(6).Children(func() {
		ui.Text("认证").FontSize(12).Color(theme.MutedForeground)
		if ui.Select(&folder.Auth.Type, folderAuthTypes, authTypeLabel).Width(300).Label("文件夹认证类型").Changed() {
			m.persist()
		}
		switch folder.Auth.Type {
		case store.AuthInherit:
			eff, source := mod.EffectiveFolderAuth(folder)
			ui.Column().Gap(6).Children(func() {
				ui.Row().Gap(8).Items(ui.Center).Children(func() {
					ui.Row().PadSides(1, 6, 1, 6).Radius(skin.Radius(6)).Background(m.accentSoft(0.14)).Children(func() {
						ui.Text("继承").FontSize(10).Bold().Color(m.accentText())
					})
					if source == "未配置" {
						ui.Text("上级未配置认证").FontSize(12).Bold()
					} else {
						ui.Text("继承自" + source).FontSize(12).Bold()
					}
				})
				m.authSummary(theme, eff)
			})
		case store.AuthNone:
			ui.Text("该文件夹不使用认证（覆盖上级配置）。").FontSize(12).Muted()
		default:
			m.authFields(theme, folder.Auth, "folder:"+folder.ID, func() { m.persist() })
		}
	})
}
