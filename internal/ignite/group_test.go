package ignite

import (
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
)

func TestServiceSupportsMultipleGroupsAndPersists(t *testing.T) {
	m, _ := setupModel(t)
	svc, _ := m.eng.Service("svc-aaa")
	setServiceGroups(&svc, []string{"分包管理"})
	m.eng.UpdateService(svc)
	m.eng.AddFolder("分包管理", "后端")
	if !m.eng.MoveServiceToFolder("svc-aaa", "后端") {
		t.Fatal("move service to folder failed")
	}
	svc, _ = m.eng.Service("svc-aaa")
	setServiceGroups(&svc, []string{"分包管理", "分包大屏"})
	m.eng.UpdateService(svc)

	reloaded := newModel(newEngine(m.eng.dataDir, m.eng.projectsRoot))
	got, _ := reloaded.eng.Service("svc-aaa")
	if names := serviceGroupNames(got); len(names) != 2 || names[0] != "分包管理" || names[1] != "分包大屏" {
		t.Fatalf("reloaded groups = %v", names)
	}
	if got.Group != "分包管理" {
		t.Fatalf("legacy primary group = %q", got.Group)
	}
	if got.folderInGroup("分包管理") != "后端" || got.folderInGroup("分包大屏") != "" {
		t.Fatalf("folder per group = %q / %q", got.folderInGroup("分包管理"), got.folderInGroup("分包大屏"))
	}
	if containsFolder(reloaded.eng.Folders("分包大屏"), "后端") {
		t.Fatal("adding a group must not copy the primary group's folder into it")
	}
	groups := groupServices(reloaded.eng.Services())
	count := 0
	for _, g := range groups {
		if g.name != "分包管理" && g.name != "分包大屏" {
			continue
		}
		found := false
		for _, s := range g.svcs {
			if s.ID == "svc-aaa" {
				found = true
			}
		}
		if !found {
			t.Fatalf("service missing from group %q", g.name)
		}
		count++
	}
	if count != 2 {
		t.Fatalf("multi-group service groups = %+v", groups)
	}

	driver := open(t, reloaded)
	for _, name := range []string{"选择项目 分包管理", "选择项目 分包大屏"} {
		if !hasHit(driver, name) {
			t.Fatalf("left sidebar missing %q", name)
		}
	}
	click(t, driver, "选择项目 分包大屏")
	if !hasHit(driver, "选择 订单服务") || hasHit(driver, "选择 库存服务") {
		t.Fatal("selecting the second group should list only services assigned to it")
	}
	click(t, driver, "选择 订单服务")
	if reloaded.selectedProject != "分包大屏" {
		t.Fatalf("selecting a service must keep the group it was shown under, got %q", reloaded.selectedProject)
	}

	// Each group can place the same service in its own folder.
	if !reloaded.eng.AddFolder("分包大屏", "大屏后端") || !reloaded.eng.MoveServiceToFolderInGroup("svc-aaa", "分包大屏", "大屏后端") {
		t.Fatal("moving the service inside its second group failed")
	}
	got, _ = reloaded.eng.Service("svc-aaa")
	if got.folderInGroup("分包管理") != "后端" || got.folderInGroup("分包大屏") != "大屏后端" || got.Folder != "后端" {
		t.Fatalf("per-group folders after move = %+v", got)
	}

	if reloaded.eng.RenameGroup("分包大屏", "大屏") != 1 {
		t.Fatal("renaming a group should update the multi-group service")
	}
	got, _ = reloaded.eng.Service("svc-aaa")
	if names := serviceGroupNames(got); len(names) != 2 || names[0] != "分包管理" || names[1] != "大屏" {
		t.Fatalf("groups after rename = %v", names)
	}
	if got.folderInGroup("分包管理") != "后端" || got.folderInGroup("大屏") != "大屏后端" {
		t.Fatalf("folders after group rename = %+v", got)
	}
}

func TestEditDialogSavesMultipleGroups(t *testing.T) {
	m, _ := setupModel(t)
	svc, _ := m.eng.Service("svc-aaa")
	setServiceGroups(&svc, []string{"分包管理"})
	m.eng.UpdateService(svc)
	other, _ := m.eng.Service("svc-bbb")
	setServiceGroups(&other, []string{"分包大屏"})
	m.eng.UpdateService(other)

	driver := open(t, m)
	click(t, driver, "选择 订单服务")
	click(t, driver, "编辑")
	if got := m.editGroups.Values(); len(got) != 1 || got[0] != "分包管理" {
		t.Fatalf("edit picker initial values = %v", got)
	}
	if !hasHit(driver, "分组") {
		t.Fatal("edit dialog should show the multi-select groups control")
	}
	choices := m.editGroups.Choices()
	chosen := false
	for i, c := range choices {
		if c.Value == "分包大屏" {
			chosen = m.editGroups.Choose(i)
			break
		}
	}
	if !chosen {
		t.Fatalf("second group option not found: %+v", choices)
	}
	if got := m.editGroups.Values(); len(got) != 2 {
		t.Fatalf("picker values after choose = %v", got)
	}
	m.editGroups.Open = false
	click(t, driver, "保存")
	if m.editOpen {
		t.Fatal("save should close the edit dialog")
	}
	got, _ := m.eng.Service("svc-aaa")
	if names := serviceGroupNames(got); len(names) != 2 || names[0] != "分包管理" || names[1] != "分包大屏" {
		t.Fatalf("saved groups = %v", names)
	}
}

func TestServiceContextMenuTogglesFolderRestart(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	snap := driver.Snapshot()
	var target gfx.Rect
	for _, hit := range snap.Hits {
		if hit.Label == "选择 订单服务" && !hit.IsLabel {
			target = hit.Bounds
			break
		}
	}
	if target.Width == 0 {
		t.Fatal("service row not found")
	}
	if err := driver.ClickButton(target.X+target.Width/2, target.Y+target.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !hasHit(driver, folderRestartLabel) {
		t.Fatal("service context menu should offer folder restart setting")
	}
	click(t, driver, folderRestartLabel)
	waitFor(t, driver, func() bool {
		svc, _ := m.eng.Service("svc-aaa")
		return svc.FolderRestart
	})
	snap = driver.Snapshot()
	target = gfx.Rect{}
	for _, hit := range snap.Hits {
		if hit.Label == "选择 订单服务" && !hit.IsLabel {
			target = hit.Bounds
			break
		}
	}
	if err := driver.ClickButton(target.X+target.Width/2, target.Y+target.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	click(t, driver, folderRestartLabel)
	waitFor(t, driver, func() bool {
		svc, _ := m.eng.Service("svc-aaa")
		return !svc.FolderRestart
	})
}

func TestLegacyMultiGroupFolderIsNotCarriedToSecondaryGroups(t *testing.T) {
	m, _ := setupModel(t)
	legacy := Service{ID: "legacy", Name: "旧服务", Group: "分包管理", Groups: []string{"分包管理", "分包大屏"}, Folder: "分包管理", CompileMode: "auto"}
	if err := saveServiceStore(filepath.Join(m.eng.dataDir, "services.json"), []Service{legacy}, map[string][]string{
		"分包管理": {"分包管理"},
		"分包大屏": {"分包管理", "用户原文件夹"},
	}); err != nil {
		t.Fatal(err)
	}
	eng := newEngine(m.eng.dataDir, m.eng.projectsRoot)
	got, ok := eng.Service("legacy")
	if !ok {
		t.Fatal("legacy service lost")
	}
	if got.folderInGroup("分包管理") != "分包管理" || got.folderInGroup("分包大屏") != "" {
		t.Fatalf("migrated folders = %+v", got)
	}
	if containsFolder(eng.Folders("分包大屏"), "分包管理") {
		t.Fatal("the folder copied into a secondary group by the old layout should be removed")
	}
	if !containsFolder(eng.Folders("分包大屏"), "用户原文件夹") {
		t.Fatal("unrelated folders must stay")
	}
}
