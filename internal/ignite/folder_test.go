package ignite

import (
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestEngineFolderOpsAndPersistence(t *testing.T) {
	m, _ := setupModel(t)
	e := m.eng

	if e.AddFolder("demo", "  ") || e.AddFolder("demo", rootFolderTitle) {
		t.Fatal("empty and reserved folder names must be rejected")
	}
	if !e.AddFolder("demo", "后端") || !e.AddFolder("demo", "网关") {
		t.Fatal("creating folders failed")
	}
	if e.AddFolder("demo", "后端") {
		t.Fatal("duplicate folder name must be rejected")
	}
	if e.AddFolder("other", "后端") == false {
		t.Fatal("same folder name in another project should be allowed")
	}
	if !e.MoveServiceToFolder("svc-aaa", "后端") || !e.MoveServiceToFolder("svc-bbb", "后端") {
		t.Fatal("moving services into folder failed")
	}
	if e.MoveServiceToFolder("svc-aaa", "不存在") {
		t.Fatal("moving into an unknown folder must fail")
	}
	if !e.RenameFolder("demo", "后端", "核心") {
		t.Fatal("rename folder failed")
	}
	if e.RenameFolder("demo", "核心", "网关") {
		t.Fatal("renaming onto an existing folder must fail")
	}
	if svc, _ := e.Service("svc-aaa"); svc.Folder != "核心" {
		t.Fatalf("service folder after rename = %q", svc.Folder)
	}

	// A fresh engine loads the same folders, including the empty one.
	m2 := newModel(newEngine(e.dataDir, e.projectsRoot))
	if got := m2.eng.Folders("demo"); len(got) != 2 || got[0] != "核心" || got[1] != "网关" {
		t.Fatalf("reloaded folders = %v", got)
	}
	if svc, _ := m2.eng.Service("svc-aaa"); svc.Folder != "核心" {
		t.Fatalf("reloaded service folder = %q", svc.Folder)
	}

	if !m2.eng.RemoveFolder("demo", "核心") {
		t.Fatal("remove folder failed")
	}
	if svc, _ := m2.eng.Service("svc-aaa"); svc.Folder != "" {
		t.Fatalf("service should go back to project root, folder = %q", svc.Folder)
	}
	if got := m2.eng.Folders("demo"); len(got) != 1 || got[0] != "网关" {
		t.Fatalf("folders after removal = %v", got)
	}
}

func TestFolderSectionsSelectionAndProjectArrow(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "后端")
	m.eng.AddFolder("demo", "空文件夹")
	m.eng.MoveServiceToFolder("svc-aaa", "后端")
	m.svcFilter = ""
	driver := open(t, m)

	for _, name := range []string{
		"选择项目 demo", "折叠项目 demo",
		"选择文件夹 后端", "启动文件夹 后端",
	} {
		if !hasHit(driver, name) {
			t.Fatalf("左栏缺少 %q", name)
		}
	}
	for _, name := range []string{"折叠文件夹 后端", "展开文件夹 后端", "选择文件夹服务 订单服务"} {
		if hasHit(driver, name) {
			t.Fatalf("左栏不应显示文件夹展开控件或嵌套服务 %q", name)
		}
	}
	// 未勾选的服务即使正在运行，也不能参与文件夹批量重启。
	for _, name := range []string{"停止文件夹 后端", "重启文件夹 后端"} {
		if !hitDisabled(driver, name) {
			t.Fatalf("没有运行中的服务时应禁用 %q", name)
		}
	}
	m.eng.Runtime("svc-aaa").setStatus(StatusRunning, "")
	m.eng.invalidate()
	_ = driver.Advance(20 * 1e6)
	if hitDisabled(driver, "停止文件夹 后端") || !hitDisabled(driver, "重启文件夹 后端") {
		t.Fatal("未勾选的运行中服务可以停止，但不能批量重启")
	}
	if !hasHit(driver, "重启 订单服务") {
		t.Fatal("未勾选的运行中服务仍应支持单独重启")
	}
	m.eng.Runtime("svc-aaa").setStatus(StatusStopped, "")
	m.eng.invalidate()
	_ = driver.Advance(20 * 1e6)
	// Project view: root section, folder sections, empty folder placeholder.
	if !shows(driver, rootFolderTitle) || !shows(driver, "暂无服务") {
		t.Fatal("project view should show the root section and the empty-folder placeholder")
	}
	if !hasHit(driver, "选择 库存服务") || !hasHit(driver, "选择 订单服务") {
		t.Fatal("project view should show all services")
	}

	click(t, driver, "选择文件夹 后端")
	if m.selectedFolder != "后端" {
		t.Fatalf("selectedFolder = %q", m.selectedFolder)
	}
	if !hasHit(driver, "选择 订单服务") || hasHit(driver, "选择 库存服务") {
		t.Fatal("folder view should show only its own services")
	}
	if !hasHit(driver, "重启组") || !hitDisabled(driver, "重启组") {
		t.Fatal("文件夹工具栏应显示批量重启按钮，且没有符合条件的服务时禁用")
	}

	// 点击箭头只收起左栏，不改变当前查看的文件夹。
	click(t, driver, "折叠项目 demo")
	if hasHit(driver, "选择文件夹 后端") {
		t.Fatal("点击项目箭头应收起文件夹行")
	}
	if m.selectedFolder != "后端" || !hasHit(driver, "选择 订单服务") {
		t.Fatal("点击箭头不应改变当前查看的服务")
	}
	if expanded, saved := newModel(m.eng).expanded["demo"]; !saved || expanded {
		t.Fatal("项目折叠状态应在重启后保留")
	}

	// 点击项目名称查看整个项目；不会顺带展开左栏。
	click(t, driver, "选择项目 demo")
	if m.selectedFolder != "" {
		t.Fatal("点击项目名称应退出文件夹视图")
	}
	if !hasHit(driver, "选择 库存服务") || !hasHit(driver, "选择 订单服务") {
		t.Fatal("点击项目名称应查看项目全部服务")
	}
	if hasHit(driver, "选择文件夹 后端") {
		t.Fatal("点击项目名称不应展开左栏")
	}

	// 再次点击箭头只展开，不改变当前查看的项目。
	click(t, driver, "展开项目 demo")
	if !hasHit(driver, "选择文件夹 后端") || m.selectedFolder != "" {
		t.Fatal("点击箭头应展开文件夹行且保持当前查看的项目")
	}

	click(t, driver, "选择文件夹 后端")
	m2 := newModel(m.eng)
	if m2.selectedFolder != "后端" {
		t.Fatalf("folder selection not persisted: %q", m2.selectedFolder)
	}
	m2.deleteFolder("demo", "后端")
	if m2.selectedFolder != "" {
		t.Fatalf("deleted folder should fall back to project, got %q", m2.selectedFolder)
	}
	m3 := newModel(m.eng)
	if m3.selectedFolder != "" {
		t.Fatalf("fallback not persisted: %q", m3.selectedFolder)
	}
}

func TestFolderFilterHidesEmptySections(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "后端")
	m.eng.AddFolder("demo", "空文件夹")
	m.eng.MoveServiceToFolder("svc-aaa", "后端")
	m.svcFilter = "订单"
	driver := open(t, m)
	if !shows(driver, "后端") {
		t.Fatal("matching folder section should stay visible")
	}
	emptyNameCount := 0
	for _, label := range driver.Snapshot().Labels {
		if label.Value == "空文件夹" {
			emptyNameCount++
		}
	}
	if emptyNameCount != 1 || shows(driver, "暂无服务") || shows(driver, rootFolderTitle) {
		t.Fatal("sections without matches should be hidden while filtering")
	}
	if !shows(driver, "匹配 1 个服务") {
		t.Fatal("filter count should be shown")
	}
}

func TestFolderNameValidationAndRename(t *testing.T) {
	m, _ := setupModel(t)
	m.openNewFolder("demo")
	if m.folderModalText != "" {
		t.Fatalf("新建文件夹弹框的文件夹名应为空，得到 %q", m.folderModalText)
	}
	m.folderModalText = "核心"
	m.saveFolderModal()
	if m.folderModalOpen || len(m.eng.Folders("demo")) != 1 {
		t.Fatal("new folder should be created and close the modal")
	}
	m.openNewFolder("demo")
	if m.folderModalText != "" {
		t.Fatalf("再次新建时文件夹名也应为空，得到 %q", m.folderModalText)
	}
	m.folderModalText = "核心"
	m.saveFolderModal()
	if !m.folderModalOpen || len(m.eng.Folders("demo")) != 1 {
		t.Fatal("duplicate name should be rejected")
	}
	m.folderModalText = rootFolderTitle
	m.saveFolderModal()
	if !m.folderModalOpen || len(m.eng.Folders("demo")) != 1 {
		t.Fatal("reserved name should be rejected")
	}
	m.folderModalText = "   "
	m.saveFolderModal()
	if !m.folderModalOpen {
		t.Fatal("empty name should be rejected")
	}
	m.folderModalOpen = false

	m.eng.MoveServiceToFolder("svc-aaa", "核心")
	m.selectFolder("demo", "核心")
	m.openRenameFolder("demo", "核心")
	m.folderModalText = "核心后端"
	m.saveFolderModal()
	if m.selectedFolder != "核心后端" {
		t.Fatalf("rename should keep selection, got %q", m.selectedFolder)
	}
	if svc, _ := m.eng.Service("svc-aaa"); svc.Folder != "核心后端" {
		t.Fatalf("service folder after rename = %q", svc.Folder)
	}
}

func TestFolderDragAndDrop(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "A")
	m.eng.AddFolder("demo", "B")
	m.eng.AddFolder("other", "C")
	srcFolder, dstFolder := gfx.IDFromBits(1), gfx.IDFromBits(2)
	otherFolder := gfx.IDFromBits(5)
	m.dragItems = map[gfx.ID]dragItem{
		srcFolder:   {Kind: "folder", Name: "A", Project: "demo"},
		dstFolder:   {Kind: "folder", Name: "B", Project: "demo"},
		otherFolder: {Kind: "folder", Name: "C", Project: "other"},
	}
	if !m.canDrop(srcFolder, dstFolder) || m.canDrop(srcFolder, otherFolder) {
		t.Fatal("folders can be reordered only within their project")
	}
	m.dropItem(dstFolder, srcFolder)
	if got := m.eng.Folders("demo"); len(got) != 2 || got[0] != "B" || got[1] != "A" {
		t.Fatalf("folder order = %v", got)
	}
}

func TestFolderSectionBulkButtonsInServicePane(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "后端")
	m.eng.AddFolder("demo", "空文件夹")
	m.eng.MoveServiceToFolder("svc-aaa", "后端")
	m.eng.Runtime("svc-aaa").setStatus(StatusRunning, "")
	driver := open(t, m)

	for _, name := range []string{"启动组 后端", "停止组 后端", "重启组 后端"} {
		if !hasHit(driver, name) {
			t.Fatalf("服务栏文件夹标题右侧缺少 %q", name)
		}
	}
	// 后端里只有运行中的服务：不能再次启动，可以停止，未勾选批量重启时重启禁用。
	if !hitDisabled(driver, "启动组 后端") || hitDisabled(driver, "停止组 后端") || !hitDisabled(driver, "重启组 后端") {
		t.Fatal("文件夹批量按钮的禁用状态应与文件夹内服务状态一致")
	}
	for _, action := range []string{"启动组 ", "停止组 ", "重启组 "} {
		if !hitDisabled(driver, action+"空文件夹") {
			t.Fatalf("空文件夹的 %q 应禁用", action)
		}
	}
	// 未放入文件夹的根分组不显示文件夹批量按钮。
	for _, action := range []string{"启动组 ", "停止组 ", "重启组 "} {
		if hasHit(driver, action+rootFolderTitle) {
			t.Fatalf("根分组不应显示 %q", action)
		}
	}
	// 按钮位于文件夹标题文字右侧，尺寸保持 24×24。
	titleRight := float32(0)
	for _, label := range driver.Snapshot().Labels {
		if label.Value == "后端" {
			titleRight = label.Bounds.Right()
		}
	}
	for _, hit := range driver.Snapshot().Hits {
		if hit.IsLabel || (hit.Label != "启动组 后端" && hit.Label != "停止组 后端" && hit.Label != "重启组 后端") {
			continue
		}
		if hit.Bounds.X < titleRight || hit.Bounds.Width != 24 || hit.Bounds.Height != 24 {
			t.Fatalf("%q 应在文件夹标题右侧且为 24×24：%+v", hit.Label, hit.Bounds)
		}
	}

	// 编译中的服务点停止会取消当前启动任务，以此验证按钮已接上文件夹操作。
	rt := m.eng.Runtime("svc-aaa")
	cancelled := false
	rt.mu.Lock()
	rt.status = StatusCompiling
	rt.cancel = func() { cancelled = true }
	rt.mu.Unlock()
	m.eng.invalidate()
	_ = driver.Advance(20 * 1e6)
	if hitDisabled(driver, "停止组 后端") {
		t.Fatal("编译中的服务应可以停止")
	}
	click(t, driver, "停止组 后端")
	if !cancelled {
		t.Fatal("点击文件夹停止按钮应调用文件夹停止操作")
	}
	rt.mu.Lock()
	rt.status = StatusStopped
	rt.cancel = nil
	rt.mu.Unlock()
	m.eng.invalidate()
	_ = driver.Advance(20 * 1e6)
	if hitDisabled(driver, "启动组 后端") || !hitDisabled(driver, "停止组 后端") {
		t.Fatal("服务停止后启动应可用、停止应禁用")
	}

	// 进入文件夹视图后分组按钮收起，只保留工具栏的启动组/停止组/重启组。
	click(t, driver, "选择文件夹 后端")
	if hasHit(driver, "启动组 后端") || !hasHit(driver, "启动组") {
		t.Fatal("文件夹视图应仅显示工具栏的组操作按钮")
	}
}

func TestFolderRestartTargets(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "应用")
	m.eng.AddFolder("demo", "其他")
	m.eng.MoveServiceToFolder("svc-aaa", "应用")
	m.eng.Runtime("svc-aaa").setStatus(StatusRunning, "")
	m.eng.AddServices([]Service{
		{ID: "gateway", Name: "网关服务", Group: "demo", Folder: "应用", FolderRestart: true},
		{ID: "npm", Name: "前端", Kind: "npm", Group: "demo", Folder: "应用", FolderRestart: true},
		{ID: "stopped", Name: "未启动服务", Group: "demo", Folder: "应用", FolderRestart: true},
		{ID: "starting", Name: "启动中服务", Group: "demo", Folder: "应用", FolderRestart: true},
		{ID: "compiling", Name: "编译中服务", Group: "demo", Folder: "应用", FolderRestart: true},
		{ID: "stopping", Name: "停止中服务", Group: "demo", Folder: "应用", FolderRestart: true},
		{ID: "other", Name: "其他服务", Group: "demo", Folder: "其他", FolderRestart: true},
	})
	m.eng.Runtime("gateway").setStatus(StatusRunning, "")
	m.eng.Runtime("npm").setStatus(StatusRunning, "")
	m.eng.Runtime("starting").setStatus(StatusStarting, "")
	m.eng.Runtime("compiling").setStatus(StatusCompiling, "")
	m.eng.Runtime("stopping").setStatus(StatusStopping, "")
	m.eng.Runtime("other").setStatus(StatusRunning, "")

	got := m.folderRestartTargets("demo", "应用")
	if len(got) != 3 || got[0].ID != "gateway" || got[1].ID != "npm" || got[2].ID != "starting" {
		t.Fatalf("应重启当前文件夹已勾选的运行中和启动中服务，实际为 %+v", got)
	}
	m.selectFolder("demo", "应用")
	driver := open(t, m)
	for _, name := range []string{"重启文件夹 应用", "重启组"} {
		if !hasHit(driver, name) || hitDisabled(driver, name) {
			t.Fatalf("有符合条件的服务时应可以操作 %q", name)
		}
	}
}

func TestFolderSidebarButtonsAndServiceTags(t *testing.T) {
	m, _ := setupModel(t)
	folder := "这是一个专门用于验证侧栏按钮尺寸的长文件夹名称"
	m.eng.AddFolder("demo", folder)
	m.eng.MoveServiceToFolder("svc-aaa", folder)
	m.eng.AddServices([]Service{{ID: "npm", Name: "前端", Kind: "npm", Group: "demo", Folder: folder}})
	driver := open(t, m)
	snapshot := driver.Snapshot()
	if hasHit(driver, "选择文件夹服务 订单服务") || hasHit(driver, "选择文件夹服务 前端") {
		t.Fatal("左侧栏不应显示嵌套在文件夹下的服务")
	}
	for _, action := range []string{"启动文件夹 ", "停止文件夹 ", "重启文件夹 "} {
		name := action + folder
		found := false
		for _, hit := range snapshot.Hits {
			if hit.Label == name && !hit.IsLabel {
				found = true
				if hit.Bounds.Width != 24 || hit.Bounds.Height != 24 {
					t.Fatalf("长文件夹名称不应挤压 %q：%+v", name, hit.Bounds)
				}
			}
		}
		if !found {
			t.Fatalf("左侧栏缺少 %q", name)
		}
	}
	click(t, driver, "选择文件夹 "+folder)
	snapshot = driver.Snapshot()
	for name, tag := range map[string]string{"订单服务": "Java", "前端": "npm"} {
		found := false
		for _, hit := range snapshot.Hits {
			if hit.Label != "选择 "+name || hit.IsLabel {
				continue
			}
			for _, label := range snapshot.Labels {
				if label.Value == tag && label.Bounds.X >= hit.Bounds.X && label.Bounds.Right() <= hit.Bounds.Right() &&
					label.Bounds.Y >= hit.Bounds.Y && label.Bounds.Bottom() <= hit.Bounds.Bottom() {
					found = true
				}
			}
		}
		if !found {
			t.Fatalf("服务栏中的 %q 缺少 %q 标签", name, tag)
		}
	}
}

func hitDisabled(driver *app.Driver, name string) bool {
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == name && !hit.IsLabel {
			return hit.Disabled
		}
	}
	return false
}

func TestProjectRowHasNoBulkButtonsAndRestartTargets(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "后端")
	m.eng.MoveServiceToFolder("svc-aaa", "后端")
	svc, _ := m.eng.Service("svc-aaa")
	svc.FolderRestart = true
	m.eng.UpdateService(svc)
	driver := open(t, m)
	for _, name := range []string{"启动项目 demo", "停止项目 demo", "重启项目 demo"} {
		if hasHit(driver, name) {
			t.Fatalf("项目行不应再显示批量操作按钮 %q", name)
		}
	}
	m.eng.Runtime("svc-aaa").setStatus(StatusRunning, "")
	other, _ := m.eng.Service("svc-bbb")
	other.FolderRestart = true
	m.eng.UpdateService(other)
	m.eng.Runtime("svc-bbb").setStatus(StatusRunning, "")
	got := m.projectRestartTargets("demo")
	if len(got) != 2 {
		t.Fatalf("project restart targets = %+v", got)
	}
}

func TestNewFolderDialogStartsEmptyAndFocused(t *testing.T) {
	m, _ := setupModel(t)
	m.openNewFolder("demo")
	driver := open(t, m)
	if m.folderModalText != "" {
		t.Fatalf("新建文件夹弹框应初始为空，得到 %q", m.folderModalText)
	}
	if err := driver.Type("核心"); err != nil {
		t.Fatalf("弹框打开后文件夹名输入框应自动获得焦点：%v", err)
	}
	if m.folderModalText != "核心" {
		t.Fatalf("folder name after typing = %q", m.folderModalText)
	}
	click(t, driver, "保存")
	if len(m.eng.Folders("demo")) != 1 || m.eng.Folders("demo")[0] != "核心" {
		t.Fatalf("folders = %v", m.eng.Folders("demo"))
	}
}

func TestFolderContextMenuDeletesFolder(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "后端")
	driver := open(t, m)
	var bounds gfx.Rect
	for _, hit := range driver.Snapshot().Hits {
		if hit.Label == "选择文件夹 后端" && !hit.IsLabel {
			bounds = hit.Bounds
			break
		}
	}
	if bounds.Width == 0 {
		t.Fatal("folder row not found")
	}
	if err := driver.ClickButton(bounds.X+70, bounds.Y+bounds.Height/2, gfx.PointerButtonSecondary); err != nil {
		t.Fatal(err)
	}
	if !hasHit(driver, "删除文件夹") {
		t.Fatal("folder context menu should offer delete")
	}
	click(t, driver, "删除文件夹")
	waitFor(t, driver, func() bool { return len(m.eng.Folders("demo")) == 0 })
}

func TestProjectNamesAlignWithOrWithoutFolders(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.AddFolder("demo", "后端")
	m.eng.AddServices([]Service{{ID: "svc-other", Name: "其他服务", Group: "plain", CompileMode: "auto"}})
	driver := open(t, m)
	x := map[string]float32{}
	for _, label := range driver.Snapshot().Labels {
		if label.Value == "demo" || label.Value == "plain" || label.Value == "后端" {
			x[label.Value] = label.Bounds.X
		}
	}
	if x["demo"] == 0 || x["plain"] == 0 || x["后端"] == 0 {
		t.Fatalf("missing labels: %v", x)
	}
	if x["demo"] != x["plain"] {
		t.Fatalf("有/无文件夹的项目名称应左对齐：demo=%v plain=%v", x["demo"], x["plain"])
	}
	if !(x["后端"] > x["demo"]) {
		t.Fatalf("文件夹名称应在项目名称右侧形成层级：demo=%v 后端=%v", x["demo"], x["后端"])
	}
}

func TestDragReordersFolderServicesInBothViews(t *testing.T) {
	for _, tc := range []struct {
		folderView bool
		from, to   string
		want       []string
	}{
		{true, "库存服务", "订单服务", []string{"库存服务", "订单服务"}},
		{true, "订单服务", "库存服务", []string{"库存服务", "订单服务"}},
		{false, "库存服务", "订单服务", []string{"库存服务", "订单服务"}},
		{false, "订单服务", "库存服务", []string{"库存服务", "订单服务"}},
	} {
		folderView := tc.folderView
		m, _ := setupModel(t)
		m.eng.AddFolder("demo", "后端")
		m.eng.MoveServiceToFolder("svc-aaa", "后端")
		m.eng.MoveServiceToFolder("svc-bbb", "后端")
		driver := open(t, m)
		if folderView {
			click(t, driver, "选择文件夹 后端")
		}
		start := labelCenter(t, driver, tc.from)
		end := labelCenter(t, driver, tc.to)
		if err := driver.Press(start.X, start.Y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		for i := 1; i <= 6; i++ {
			f := float32(i) / 6
			if err := driver.Move(start.X+(end.X-start.X)*f, start.Y+(end.Y-start.Y)*f); err != nil {
				t.Fatal(err)
			}
		}
		if m.drag.Target() == (gfx.ID{}) {
			t.Fatalf("dragging a folder service (%v) over another should highlight a drop target", folderView)
		}
		if err := driver.Release(end.X, end.Y, gfx.PointerButtonPrimary); err != nil {
			t.Fatal(err)
		}
		want := tc.want
		waitFor(t, driver, func() bool {
			return equalStrings(serviceOrder(m.eng, "demo", false), want)
		})
	}
}

func labelCenter(t *testing.T, driver *app.Driver, value string) gfx.Point {
	t.Helper()
	for _, label := range driver.Snapshot().Labels {
		if label.Value == value {
			return gfx.Point{X: label.Bounds.X + label.Bounds.Width/2, Y: label.Bounds.Y + label.Bounds.Height/2}
		}
	}
	t.Fatalf("no painted label %q", value)
	return gfx.Point{}
}

func TestSidebarDoesNotRepeatRunningTotal(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.Runtime("svc-aaa").setStatus(StatusRunning, "")
	driver := open(t, m)
	for _, label := range driver.Snapshot().Labels {
		if label.Value == "1 运行中" {
			t.Fatal("左侧栏顶部不应重复显示运行中总数")
		}
	}
	if !hasHit(driver, "选择项目 demo") {
		t.Fatal("project row should stay visible")
	}
}
