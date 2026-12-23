package pdmaner

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

const samplePDMA = `{
  "name": "示例模型",
  "describe": "测试",
  "avatar": "",
  "version": "4.7.0",
  "createdTime": "2024-1-19 16:23:16",
  "updatedTime": "2024-1-24 14:43:36",
  "dbConns": [],
  "profile": {
    "default": {"db": "DB-MYSQL", "entityInitFields": [
      {"defKey": "ID", "defName": "主键", "type": "", "len": 32, "baseType": "BT-STRING", "id": "INIT-ID"}
    ]},
    "dataTypeSupports": [{"defKey": "MYSQL", "id": "DB-MYSQL"}]
  },
  "entities": [
    {
      "defKey": "T_USER",
      "defName": "用户",
      "comment": "",
      "properties": {"partitionBy": ""},
      "headers": [{"refKey": "defKey", "hideInGraph": false, "freeze": false}],
      "fields": [
        {"defKey": "USER_ID", "defName": "用户ID", "comment": "主键", "type": "VARCHAR2", "len": 32, "scale": "", "primaryKey": true, "notNull": true, "autoIncrement": false, "defaultValue": "", "hideInGraph": false, "refDict": "", "domain": "", "uiHint": "", "id": "F1", "baseType": "BT-STRING", "isStandard": false, "attr1": "keep"}
      ],
      "correlations": [],
      "indexes": [],
      "id": "E1",
      "type": "P",
      "sysProps": {"nameTemplate": "{defKey}[{defName}]"},
      "env": {"custom": true},
      "notes": {"any": "kept"}
    }
  ],
  "views": [{"defKey": "V1", "defName": "视图一", "comment": "", "id": "VW1", "fields": [{"defKey": "F", "defName": "字段", "type": "VARCHAR", "len": 10}]}],
  "dicts": [
    {"defKey": "Status", "defName": "状态", "sort": "", "intro": "", "id": "D1", "items": [
      {"defKey": "0", "defName": "关闭", "sort": "", "parentKey": "", "intro": "", "enabled": true, "attr1": "", "attr2": "", "attr3": "", "id": "DI1"},
      {"defKey": "1", "defName": "开启", "sort": "", "parentKey": "", "intro": "", "enabled": true, "attr1": "", "attr2": "", "attr3": "", "id": "DI2"}
    ]}
  ],
  "viewGroups": [],
  "dataTypeMapping": {"referURL": "", "mappings": [
    {"defKey": "string", "defName": "字串", "id": "BT-STRING", "DB-MYSQL": "VARCHAR"},
    {"defKey": "int", "defName": "整数", "id": "BT-INT", "DB-MYSQL": "INT"}
  ]},
  "domains": [{"defKey": "Name", "defName": "名称", "applyFor": "BT-STRING", "len": 90, "scale": "", "uiHint": "", "id": "DM1"}],
  "diagrams": [{"defKey": "D", "defName": "关系图", "comment": "", "id": "DG1", "canvasData": {"cells": [{"id": "c1"}]}}],
  "standardFields": [],
  "customTop": {"keep": [1, 2, 3]}
}`

func writeSample(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "sample.pdma.json")
	if err := os.WriteFile(path, []byte(samplePDMA), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestOpenAndMeta(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	if m.proj.Name != "示例模型" || len(m.proj.Entities) != 1 {
		t.Fatalf("unexpected project: %q entities=%d", m.proj.Name, len(m.proj.Entities))
	}
	if m.dbName != "MYSQL" || m.typeLabel("BT-INT") != "整数 · INT" {
		t.Fatalf("db=%q type=%q", m.dbName, m.typeLabel("BT-INT"))
	}
	if len(m.views) != 1 || m.views[0].DefKey != "V1" || len(m.views[0].Fields) != 1 {
		t.Fatalf("views parsed wrong: %+v", m.views)
	}
	if len(m.diagrams) != 1 || len(m.diagrams[0].Canvas.Cells) != 1 {
		t.Fatalf("diagrams parsed wrong: %+v", m.diagrams)
	}
	if m.dictLabel("D1") != "状态 (Status)" {
		t.Fatalf("dict label = %q", m.dictLabel("D1"))
	}
}

func TestEditSaveRoundTripPreservesUnknown(t *testing.T) {
	path := writeSample(t)
	m, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	e := m.proj.Entities[0]
	e.DefName = "用户表"
	m.addField(e.ID)
	m.addDict()
	d := m.proj.Dicts[len(m.proj.Dicts)-1]
	m.addDictItem(d.ID)
	m.addDomain()
	if !m.dirty {
		t.Fatal("edits should mark dirty")
	}
	m.saveTo(path)
	if m.dirty {
		t.Fatal("save should clear dirty")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if _, ok := doc["customTop"]; !ok {
		t.Fatal("top-level unknown key was lost")
	}
	ents := doc["entities"].([]any)
	ent := ents[0].(map[string]any)
	if ent["defName"] != "用户表" {
		t.Fatalf("entity name not saved: %v", ent["defName"])
	}
	if _, ok := ent["env"]; !ok {
		t.Fatal("entity unknown key env was lost")
	}
	if _, ok := ent["notes"]; !ok {
		t.Fatal("entity unknown key notes was lost")
	}
	fields := ent["fields"].([]any)
	if len(fields) != 2 {
		t.Fatalf("fields = %d, want 2", len(fields))
	}
	orig := fields[0].(map[string]any)
	if orig["attr1"] != "keep" || orig["isStandard"] != false {
		t.Fatalf("field extras lost: %v", orig)
	}
	nf := fields[1].(map[string]any)
	if nf["baseType"] != "BT-STRING" || nf["type"] != "VARCHAR" || nf["id"] == "" {
		t.Fatalf("new field wrong: %v", nf)
	}
	if doc["views"] == nil || doc["diagrams"] == nil {
		t.Fatal("views/diagrams lost")
	}
	// Reopening the saved file works.
	if _, err := OpenPath(path); err != nil {
		t.Fatalf("reopen saved file: %v", err)
	}
}

func TestAddDictItemNumericKeys(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	d := m.proj.Dicts[0]
	m.addDictItem(d.ID)
	if got := d.Items[len(d.Items)-1].DefKey; got != "2" {
		t.Fatalf("new item key = %q, want 2", got)
	}
}

func TestDeleteEntityAndDict(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.openTab(selEntity, "E1")
	m.openTab(selDict, "D1")
	m.removeEntity("E1")
	if len(m.proj.Entities) != 0 {
		t.Fatalf("remove entity failed: %d", len(m.proj.Entities))
	}
	for _, tab := range m.tabs {
		if tab.Kind == selEntity && tab.ID == "E1" {
			t.Fatal("entity tab should close with the entity")
		}
	}
	m.removeDictItem("D1", "DI1")
	if len(m.proj.Dicts[0].Items) != 1 {
		t.Fatal("remove dict item failed")
	}
	m.removeDict("D1")
	if len(m.proj.Dicts) != 0 {
		t.Fatal("remove dict failed")
	}
	if len(m.tabs) == 0 || m.activeTabRef().Kind != selOverview {
		t.Fatalf("active tab after removing selected item: %+v", m.activeTabRef())
	}
	m.removeDomain("DM1")
	if len(m.proj.Domains) != 0 {
		t.Fatal("remove domain failed")
	}
}

func TestNewProjectFromTemplate(t *testing.T) {
	m := New()
	m.newProject()
	if m.proj == nil || m.proj.Version != "4.7.0" || m.proj.Name != "新建模型" {
		t.Fatalf("new project wrong: %+v", m.proj)
	}
	if len(m.typeOptions) == 0 || m.defaultTypeID == "" {
		t.Fatalf("type mapping missing: %d", len(m.typeOptions))
	}
	m.addEntity()
	if len(m.proj.Entities) != 1 {
		t.Fatal("add entity failed")
	}
	e := m.proj.Entities[0]
	if e.DefKey != "NEW_TABLE" || len(e.Fields) == 0 {
		t.Fatalf("new entity wrong: %+v", e)
	}
	if e.Fields[0].ID == "ADB3AD14-6603-43E2-8261-114E32442B5B" {
		t.Fatal("init field id should be regenerated")
	}
	before := len(e.Fields)
	m.addField(e.ID)
	if len(e.Fields) != before+1 {
		t.Fatal("add field failed")
	}
	nf := e.Fields[len(e.Fields)-1]
	if nf.DefKey != "NEW_FIELD" || nf.BaseType != m.defaultTypeID || nf.Type != m.defaultSQL {
		t.Fatalf("new field wrong: %+v (default %q %q)", nf, m.defaultTypeID, m.defaultSQL)
	}
	// Saving to a path works and keeps 4.7 structure.
	path := filepath.Join(t.TempDir(), "new.pdma.json")
	if err := m.saveFile(path); err != nil {
		t.Fatal(err)
	}
	m2, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(m2.proj.Entities) != 1 || m2.proj.Name != m2.proj.Name {
		t.Fatal("saved new project did not reopen")
	}
}

func TestJSONTextKeepsNumbers(t *testing.T) {
	f := &Field{Len: "32", Scale: ""}
	raw, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	_ = json.Unmarshal(raw, &got)
	if _, ok := got["len"].(float64); !ok {
		t.Fatalf("len should stay numeric: %#v", got["len"])
	}
	if got["scale"] != "" {
		t.Fatalf("scale should be empty string: %#v", got["scale"])
	}
}

func TestTabsOpenSwitchAndClose(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.tabs) != 1 || m.tabs[0].Kind != selOverview {
		t.Fatalf("initial tabs = %+v", m.tabs)
	}
	m.openTab(selEntity, "E1")
	m.openTab(selDict, "D1")
	m.openTab(selEntity, "E1")
	if len(m.tabs) != 3 || m.activeTab != 1 || m.activeTabRef().Kind != selEntity {
		t.Fatalf("tabs after open = %+v active=%d", m.tabs, m.activeTab)
	}
	m.closeTab(1)
	if m.activeTabRef().Kind != selDict {
		t.Fatalf("active after close = %+v", m.activeTabRef())
	}
	m.closeTab(0) // overview cannot be closed
	if len(m.tabs) != 2 {
		t.Fatalf("overview should stay: %+v", m.tabs)
	}
}

func TestFileListRemembersOpenedFiles(t *testing.T) {
	dir := t.TempDir()
	prefs := filepath.Join(dir, "pdma-files.json")
	path := writeSample(t)
	m := NewWithPrefs(prefs)
	if err := m.openFile(path); err != nil {
		t.Fatal(err)
	}
	m2 := NewWithPrefs(prefs)
	if len(m2.fileList) != 1 || m2.fileList[0] != path {
		t.Fatalf("remembered files = %v", m2.fileList)
	}
}

func TestEntityTitleFormat(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	e := m.proj.Entities[0]
	if got := entityTitle(e); got != "T_USER[用户]" {
		t.Fatalf("entityTitle = %q", got)
	}
	if got := m.tabTitle(tabRef{Kind: selEntity, ID: e.ID}); got != "用户" {
		t.Fatalf("tab title = %q", got)
	}
}

func TestFileListKeepsOrderAndDragReorders(t *testing.T) {
	dir := t.TempDir()
	prefs := filepath.Join(dir, "pdma-files.json")
	a := filepath.Join(dir, "a.pdma.json")
	b := filepath.Join(dir, "b.pdma.json")
	_ = os.WriteFile(a, []byte(samplePDMA), 0o644)
	_ = os.WriteFile(b, []byte(samplePDMA), 0o644)
	m := NewWithPrefs(prefs)
	if err := m.openFile(a); err != nil {
		t.Fatal(err)
	}
	if err := m.openFile(b); err != nil {
		t.Fatal(err)
	}
	// Reopening an existing file does not move it.
	if err := m.openFile(a); err != nil {
		t.Fatal(err)
	}
	if len(m.fileList) != 2 || m.fileList[0] != a || m.fileList[1] != b {
		t.Fatalf("order changed unexpectedly: %v", m.fileList)
	}
	// Manual drag: move b before a.
	idB, idA := gfx.Item(1), gfx.Item(2)
	m.fileTargets = map[gfx.ID]string{idB: b, idA: a}
	m.dropFile(idB, idA)
	if len(m.fileList) != 2 || m.fileList[0] != b || m.fileList[1] != a {
		t.Fatalf("drag reorder failed: %v", m.fileList)
	}
	m2 := NewWithPrefs(prefs)
	if len(m2.fileList) != 2 || m2.fileList[0] != b {
		t.Fatalf("reordered list not persisted: %v", m2.fileList)
	}
}

func TestEntityFiltersAndFileDisplayName(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(m.filteredEntities()) != 1 {
		t.Fatal("no filter should return every entity")
	}
	m.tableQuery = "user"
	if got := m.filteredEntities(); len(got) != 1 || got[0].ID != "E1" {
		t.Fatalf("table query user matched %d", len(got))
	}
	m.tableQuery = "nope"
	if got := m.filteredEntities(); len(got) != 0 {
		t.Fatalf("table query nope matched %d", len(got))
	}
	m.tableQuery = ""
	m.fieldQuery = "用户"
	if got := m.filteredEntities(); len(got) != 1 {
		t.Fatalf("field query 用户 matched %d", len(got))
	}
	m.fieldQuery = "nothing"
	if got := m.filteredEntities(); len(got) != 0 {
		t.Fatalf("field query nothing matched %d", len(got))
	}
	if got := displayFileName("/tmp/a/demo.pdma.json"); got != "demo" {
		t.Fatalf("displayFileName pdma = %q", got)
	}
	if got := displayFileName("/tmp/a/demo.chnr.json"); got != "demo" {
		t.Fatalf("displayFileName chnr = %q", got)
	}
	if got := displayFileName("/tmp/a/demo.chr.json"); got != "demo" {
		t.Fatalf("displayFileName chr = %q", got)
	}
}

func TestColumnResizeDragAndSessionRestore(t *testing.T) {
	dir := t.TempDir()
	prefs := filepath.Join(dir, "pdma-files.json")
	path := writeSample(t)
	m := NewWithPrefs(prefs)
	if err := m.openFile(path); err != nil {
		t.Fatal(err)
	}
	// Drag the comment column divider 60px to the right.
	startCol := m.cols.Comment
	r := m.colResizers["comment"]
	if r == nil {
		t.Fatal("missing comment column resizer")
	}
	r.handlers.Pointer(gfx.PointerEvent{Kind: gfx.PointerDown, Button: gfx.PointerButtonPrimary, X: 100})
	r.handlers.Pointer(gfx.PointerEvent{Kind: gfx.PointerMove, X: 160})
	r.handlers.Pointer(gfx.PointerEvent{Kind: gfx.PointerUp, X: 160})
	if m.cols.Comment != startCol+60 {
		t.Fatalf("comment width = %v, want %v", m.cols.Comment, startCol+60)
	}
	m.midSplit.Pos = 240
	m.openTab(selEntity, "E1")
	m.openTab(selDict, "D1")
	m.activateTab(1) // entity tab active
	m.OnClosed()

	m2 := NewWithPrefs(prefs)
	if m2.proj == nil || m2.proj.Name != "示例模型" {
		t.Fatalf("last file not restored: %+v", m2.proj)
	}
	if got := m2.activeTabRef(); got.Kind != selEntity || got.ID != "E1" {
		t.Fatalf("active tab not restored: %+v", got)
	}
	if len(m2.tabs) != 3 {
		t.Fatalf("tabs not restored: %+v", m2.tabs)
	}
	if m2.cols.Comment != startCol+60 || m2.midSplit.Pos != 240 {
		t.Fatalf("widths not restored: comment=%v mid=%v", m2.cols.Comment, m2.midSplit.Pos)
	}
}

func TestTabContextCloseActions(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	entity := tabRef{Kind: selEntity, ID: "E1"}
	dict := tabRef{Kind: selDict, ID: "D1"}
	view := tabRef{Kind: selView, ID: "VW1"}
	diagram := tabRef{Kind: selDiagram, ID: "DG1"}
	domains := tabRef{Kind: selDomains, ID: "domains"}
	for _, tab := range []tabRef{entity, dict, view, diagram, domains} {
		m.openTab(tab.Kind, tab.ID)
	}
	if len(m.tabs) != 6 {
		t.Fatalf("tabs = %+v", m.tabs)
	}
	m.setTabPinned(dict, true)
	m.closeTabsRight(entity)
	if len(m.tabs) != 3 || m.tabs[1].Kind != selEntity || m.tabs[2].Kind != selDict || !m.tabs[2].Pinned {
		t.Fatalf("close right with pinned dict: %+v", m.tabs)
	}
	m.closeTabsLeft(dict)
	if len(m.tabs) != 2 || m.tabs[0].Kind != selOverview || m.tabs[1].Kind != selDict {
		t.Fatalf("close left kept pinned dict: %+v", m.tabs)
	}
	m.closeOtherTabs(tabRef{Kind: selOverview})
	if len(m.tabs) != 2 || m.tabs[1].Kind != selDict {
		t.Fatalf("close others kept pinned: %+v", m.tabs)
	}
	m.setTabPinned(dict, false)
	m.closeAllTabs()
	if len(m.tabs) != 1 || m.tabs[0].Kind != selOverview {
		t.Fatalf("close all: %+v", m.tabs)
	}
	m.openTab(entity.Kind, entity.ID)
	m.openTab(dict.Kind, dict.ID)
	m.openTab(view.Kind, view.ID)
	m.closeOtherTabs(view)
	if len(m.tabs) != 2 || m.tabs[1].Kind != selView || m.activeTabRef().Kind != selView {
		t.Fatalf("close others on view: %+v active=%d", m.tabs, m.activeTab)
	}
}

func TestDetailPaneScrollsWithWheel(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	e := m.proj.Entities[0]
	base := *e.Fields[0]
	for i := range 40 {
		f := base
		f.ID = fmt.Sprintf("FX%d", i)
		f.DefKey = fmt.Sprintf("COL_%d", i)
		f.DefName = fmt.Sprintf("字段%d", i)
		e.Fields = append(e.Fields, &f)
	}
	// Widen columns so the table overflows horizontally too.
	m.cols.Key = 320
	m.cols.Comment = 320
	m.openTab(selEntity, "E1")

	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	firstCode := func() gfx.Rect {
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == "字段代码" {
				return h.Bounds
			}
		}
		t.Fatal("no 字段代码 field on screen")
		return gfx.Rect{}
	}
	before := firstCode()
	if err := driver.Scroll(gfx.ScrollEvent{X: 900, Y: 500, DeltaY: 300}); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	afterV := firstCode()
	if afterV.Y >= before.Y-1 {
		t.Fatalf("vertical wheel did not scroll: y %v -> %v", before.Y, afterV.Y)
	}
	if err := driver.Scroll(gfx.ScrollEvent{X: 900, Y: 500, DeltaX: 120}); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	afterH := firstCode()
	if afterH.X >= afterV.X-1 {
		t.Fatalf("horizontal wheel did not scroll: x %v -> %v", afterV.X, afterH.X)
	}
}

func TestDeleteNeedsConfirmAndUndo(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.openTab(selEntity, "E1")
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickLabel := func(label string) {
		t.Helper()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == label {
				if err := driver.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
					t.Fatal(err)
				}
				if err := driver.Pump(); err != nil {
					t.Fatal(err)
				}
				return
			}
		}
		t.Fatalf("no control labeled %q", label)
	}
	hasLabel := func(label string) bool {
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == label {
				return true
			}
		}
		return false
	}

	// Deleting a table only asks first; cancelling keeps it.
	clickLabel("删除表")
	if len(m.proj.Entities) != 1 || !m.confirmOpen {
		t.Fatalf("delete should wait for confirmation: entities=%d open=%v", len(m.proj.Entities), m.confirmOpen)
	}
	if !hasLabel("确认删除") {
		t.Fatal("confirmation dialog not shown")
	}
	clickLabel("取消")
	if m.confirmOpen || len(m.proj.Entities) != 1 {
		t.Fatalf("cancel failed: open=%v entities=%d", m.confirmOpen, len(m.proj.Entities))
	}

	// Confirming deletes, and Cmd+Z restores it.
	clickLabel("删除表")
	clickLabel("确认删除")
	if len(m.proj.Entities) != 0 {
		t.Fatalf("confirm delete failed: %d", len(m.proj.Entities))
	}
	if err := driver.Chord(ui.Primary, "z"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(m.proj.Entities) != 1 || m.proj.Entities[0].ID != "E1" {
		t.Fatalf("undo via shortcut failed: %d", len(m.proj.Entities))
	}
	if m.proj.Entities[0].Fields[0].DefKey != "USER_ID" {
		t.Fatal("undo lost field content")
	}

	// The 撤回 button restores a deleted field as well.
	clickLabel("删")
	if !m.confirmOpen || len(m.proj.Entities[0].Fields) != 1 {
		t.Fatal("field delete should wait for confirmation")
	}
	clickLabel("确认删除")
	if len(m.proj.Entities[0].Fields) != 0 {
		t.Fatalf("confirm field delete failed: %d", len(m.proj.Entities[0].Fields))
	}
	clickLabel("撤回")
	if len(m.proj.Entities[0].Fields) != 1 || m.proj.Entities[0].Fields[0].DefKey != "USER_ID" {
		t.Fatalf("undo button failed: %+v", m.proj.Entities[0].Fields)
	}
}

func TestTabTitleUsesDisplayNameOnly(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	e := m.proj.Entities[0]
	e.Comment = "用户表"
	if got := m.tabTitle(tabRef{Kind: selEntity, ID: e.ID}); got != "用户" {
		t.Fatalf("entity tab title = %q, want display name 用户", got)
	}
	m.views[0].Comment = "用户视图"
	if got := m.tabTitle(tabRef{Kind: selView, ID: m.views[0].ID}); got != "视图一" {
		t.Fatalf("view tab title = %q, want 视图一", got)
	}
	e.DefName = ""
	if got := m.tabTitle(tabRef{Kind: selEntity, ID: e.ID}); got != "T_USER" {
		t.Fatalf("empty display name fallback = %q, want T_USER", got)
	}
}
