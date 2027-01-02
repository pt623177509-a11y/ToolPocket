package pdmaner

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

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

func TestPathShownAsTooltipOnFileRow(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.pdma.json")
	b := filepath.Join(dir, "b.pdma.json")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte(samplePDMA), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := OpenPath(a)
	if err != nil {
		t.Fatal(err)
	}
	// Both files are in the recent list; a is the current one.
	if err := m.openFile(b); err != nil {
		t.Fatal(err)
	}
	if err := m.openFile(a); err != nil {
		t.Fatal(err)
	}
	driver, err := app.NewDriver(desktop.Configure(ui.NewPage(ui.PageConfig{View: m.View}), app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	findHit := func(label string) (gfx.Hit, bool) {
		t.Helper()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == label {
				return h, true
			}
		}
		return gfx.Hit{}, false
	}

	if _, ok := findHit("文件路径"); ok {
		t.Fatal("顶部不应再显示文件路径文本框")
	}
	if _, ok := findHit("打开"); ok {
		t.Fatal("去掉路径框后不应再显示「打开」按钮")
	}
	if _, ok := findHit("打开文件…"); !ok {
		t.Fatal("「打开文件…」按钮应保留")
	}
	row, ok := findHit("当前文件 a")
	if !ok {
		t.Fatal("左侧当前文件行应标记为当前文件")
	}
	if err := driver.Move(row.Bounds.X+row.Bounds.Width/2, row.Bounds.Y+row.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	var tips []string
	for _, l := range driver.Snapshot().Labels {
		if l.Layer == ui.TooltipLayer {
			tips = append(tips, l.Value)
		}
	}
	if got := strings.Join(tips, ""); got != a {
		t.Fatalf("悬浮左侧文件名应显示完整路径 %q，实际 %q", a, got)
	}

	// Clicking another file row still switches to it.
	other, ok := findHit("打开文件 b")
	if !ok {
		t.Fatal("找不到左侧文件 b")
	}
	if err := driver.Click(other.Bounds.X+other.Bounds.Width/2, other.Bounds.Y+other.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.path != b {
		t.Fatalf("点击左侧文件未切换: %q", m.path)
	}

	// Clicking the already-open file does nothing: it must not reload the
	// file and drop open tabs or unsaved edits.
	m.openTab(selEntity, "E1")
	m.dirty = true
	row, ok = findHit("当前文件 b")
	if !ok {
		t.Fatal("找不到当前文件 b")
	}
	if err := driver.Click(row.Bounds.X+row.Bounds.Width/2, row.Bounds.Y+row.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if len(m.tabs) != 2 || m.activeTabRef().Kind != selEntity || !m.dirty {
		t.Fatalf("点击当前文件行不应重新加载: tabs=%+v dirty=%v", m.tabs, m.dirty)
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
	// Dragging downward inserts after the target row.
	m2.fileTargets = map[gfx.ID]string{idB: b, idA: a}
	m2.dropFile(idB, idA)
	if len(m2.fileList) != 2 || m2.fileList[0] != a || m2.fileList[1] != b {
		t.Fatalf("downward drag should insert after target: %v", m2.fileList)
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

func TestLongDetailFieldsStartAtBeginning(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	longText := "开头" + strings.Repeat("较长的内容", 20) + "末尾"
	longNumber := JSONText(strings.Repeat("1234567890", 4))
	e := m.proj.Entities[0]
	f := e.Fields[0]
	e.DefName, e.Comment = longText, longText
	f.DefKey, f.DefName, f.DefaultValue, f.Comment = longText, longText, longText, longText
	f.Len, f.Scale = longNumber, longNumber
	d := m.proj.Dicts[0]
	d.DefKey, d.DefName, d.Intro = longText, longText, longText
	item := d.Items[0]
	item.DefKey, item.DefName, item.Intro = longText, longText, longText
	domain := m.proj.Domains[0]
	domain.DefKey, domain.DefName, domain.UiHint = longText, longText, longText
	domain.Len, domain.Scale = longNumber, longNumber
	m.proj.Name, m.proj.Describe = longText, longText

	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	findField := func(label string) (gfx.Hit, float32) {
		t.Helper()
		snapshot := driver.Snapshot()
		for i, h := range snapshot.Hits {
			if !h.IsLabel && h.Label == label {
				if text, ok := snapshot.HitTextAt(i); ok {
					return h, text.Scroll
				}
			}
		}
		t.Fatalf("找不到文本框 %q", label)
		return gfx.Hit{}, 0
	}
	for _, tc := range []struct {
		kind, id string
		labels   []string
	}{
		{selOverview, "", []string{"项目名称", "描述"}},
		{selEntity, e.ID, []string{"表显示名", "表注释", "字段代码", "字段名称", "长度", "小数位", "默认值", "字段注释"}},
		{selDict, d.ID, []string{"字典代码", "字典名称", "字典说明", "选项代码", "选项名称", "选项说明"}},
		{selDomains, "", []string{"域代码", "域名称", "长度", "小数位", "UI提示"}},
		{selEntity, e.ID, []string{"表注释", "字段注释"}},
	} {
		m.openTab(tc.kind, tc.id)
		if err := driver.Paint(); err != nil {
			t.Fatal(err)
		}
		for _, label := range tc.labels {
			if _, scroll := findField(label); scroll != 0 {
				t.Errorf("%s 的 %q 初次显示应从开头开始，滚动偏移=%v", tc.kind, label, scroll)
			}
		}
	}

	hit, _ := findField("表注释")
	if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	end := len([]rune(longText))
	if err := driver.SelectText(end, end); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"甲", "乙"} {
		if err := driver.Type(suffix); err != nil {
			t.Fatal(err)
		}
	}
	if e.Comment != longText+"甲乙" || !m.dirty {
		t.Fatal("连续编辑应保留光标位置，并将修改写回表注释")
	}
	if _, scroll := findField("表注释"); scroll <= 0 {
		t.Fatal("编辑时应仍能横向滚动到末尾")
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

	// The first press arms the delete button and keeps the table; the second
	// removes it, without a dialog.
	clickLabel("删除表")
	if len(m.proj.Entities) != 1 || m.deleteArmed == "" {
		t.Fatalf("first press should only arm: entities=%d armed=%q", len(m.proj.Entities), m.deleteArmed)
	}
	if hasLabel("确认删除") {
		t.Fatal("delete must not open a dialog")
	}
	if !hasLabel("确认") {
		t.Fatal("armed delete button not shown")
	}
	clickLabel("确认")
	if len(m.proj.Entities) != 0 {
		t.Fatalf("second press did not delete the table: %d", len(m.proj.Entities))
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
	clickLabel("删除字段")
	if len(m.proj.Entities[0].Fields) != 1 || !hasLabel("确认") {
		t.Fatal("field delete should arm first")
	}
	clickLabel("确认")
	if len(m.proj.Entities[0].Fields) != 0 {
		t.Fatalf("second press did not delete the field: %d", len(m.proj.Entities[0].Fields))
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

func TestTypeColumnAutoFitsLongTypeLabels(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	longType := "LONG_VARCHAR_EXTENDED_TYPE"
	m.typeOptions = append(m.typeOptions, typeOption{ID: "BT-LONG", Label: "超长类型", SQLType: longType})
	m.typeIDs = append(m.typeIDs, "BT-LONG")
	e := m.proj.Entities[0]
	e.Fields[0].BaseType = "BT-LONG"
	m.openTab(selEntity, "E1")
	driver, err := app.NewDriver(desktop.Configure(ui.NewPage(ui.PageConfig{View: m.View}), app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	typeWidth := func() float32 {
		for _, hit := range driver.Snapshot().Hits {
			if !hit.IsLabel && hit.Label == "字段类型" {
				return hit.Bounds.Width
			}
		}
		t.Fatal("字段类型 selector not found")
		return 0
	}
	width := typeWidth()
	if width <= defaultColumnWidths().Type {
		t.Fatalf("type column width = %v, should grow past default %v for %q", width, defaultColumnWidths().Type, longType)
	}
	visible := false
	for _, label := range driver.Snapshot().Labels {
		if label.Value == longType {
			visible = true
		}
	}
	if !visible {
		t.Fatal("the long type label should be fully visible in the selector")
	}
	// A narrower saved width cannot clip the selector; it still auto-fits.
	m.cols.Type = 60
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	if got := typeWidth(); got != width {
		t.Fatalf("auto type width changed after shrinking configured width: got %v want %v", got, width)
	}
}

// Typing into a row that was just added undoes the typed text alone; the row
// stays until the undo that removes it.
func TestUndoTypingKeepsTheAddedField(t *testing.T) {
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
	findLast := func(label string) (gfx.Rect, bool) {
		t.Helper()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		var out gfx.Rect
		found := false
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == label {
				out, found = h.Bounds, true
			}
		}
		return out, found
	}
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
	typeIntoLast := func(label, text string) {
		t.Helper()
		b, ok := findLast(label)
		if !ok {
			t.Fatalf("no field labeled %q", label)
		}
		if err := driver.Click(b.X+b.Width/2, b.Y+b.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		if err := driver.SelectText(0, 1<<20); err != nil {
			t.Fatal(err)
		}
		for _, ch := range text {
			if err := driver.Type(string(ch)); err != nil {
				t.Fatal(err)
			}
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
	}
	undo := func() {
		t.Helper()
		if err := driver.Chord(ui.Primary, "z"); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}

	before := len(m.entityByID("E1").Fields)
	clickLabel("新增字段")
	if len(m.entityByID("E1").Fields) != before+1 {
		t.Fatalf("add field failed: %d", len(m.entityByID("E1").Fields))
	}
	defaultKey := m.entityByID("E1").Fields[before].DefKey
	typeIntoLast("字段代码", "CUSTOM_CODE")
	typeIntoLast("字段名称", "自定义")
	if f := m.entityByID("E1").Fields[before]; f.DefKey != "CUSTOM_CODE" || f.DefName != "自定义" {
		t.Fatalf("typed values not in the field: %+v", f)
	}

	undo()
	fields := m.entityByID("E1").Fields
	if len(fields) != before+1 {
		t.Fatalf("undo removed the added field: %d fields", len(fields))
	}
	if fields[before].DefKey != "CUSTOM_CODE" || fields[before].DefName != "新字段" {
		t.Fatalf("first undo should revert only the name: %+v", fields[before])
	}
	undo()
	fields = m.entityByID("E1").Fields
	if len(fields) != before+1 || fields[before].DefKey != defaultKey {
		t.Fatalf("second undo should revert only the key: count=%d %+v", len(fields), fields[before])
	}
	undo()
	if got := len(m.entityByID("E1").Fields); got != before {
		t.Fatalf("third undo should remove the added field: %d fields", got)
	}
}

func TestEntityTableNameRowEditsDefKey(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.openTab(selEntity, "E1")
	driver, err := app.NewDriver(desktop.Configure(ui.NewPage(ui.PageConfig{View: m.View}), app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var hit gfx.Hit
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "表名" {
			hit = h
			break
		}
	}
	if hit.ID.IsZero() {
		t.Fatal("右侧栏没有表名输入框")
	}
	if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("T_ACCOUNT"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if e := m.entityByID("E1"); e.DefKey != "T_ACCOUNT" || !m.dirty {
		t.Fatalf("表名编辑未写回: defKey=%q dirty=%v", e.DefKey, m.dirty)
	}
}

func TestDetailFieldSelectionClearsWhenAnotherFieldIsClicked(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.openTab(selEntity, "E1")
	driver, err := app.NewDriver(desktop.Configure(ui.NewPage(ui.PageConfig{View: m.View}), app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	findField := func(label string) gfx.Hit {
		t.Helper()
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == label {
				return h
			}
		}
		t.Fatalf("找不到文本框 %q", label)
		return gfx.Hit{}
	}
	clickField := func(label string) gfx.Hit {
		t.Helper()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		hit := findField(label)
		if err := driver.Click(hit.Bounds.X+hit.Bounds.Width/2, hit.Bounds.Y+hit.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		return hit
	}
	diff := func(a, b float32) float32 {
		if a > b {
			return a - b
		}
		return b - a
	}
	selectionBands := func(field gfx.Rect) int {
		t.Helper()
		sel := gfx.LightTheme().Selection
		count := 0
		for _, p := range driver.Snapshot().Primitives {
			if p.Kind != app.RectanglePrimitive {
				continue
			}
			c := p.Color
			if diff(c.Red, sel.Red) > 0.01 || diff(c.Green, sel.Green) > 0.01 || diff(c.Blue, sel.Blue) > 0.01 || diff(c.Alpha, sel.Alpha) > 0.01 {
				continue
			}
			if p.Bounds.Right() <= field.X || p.Bounds.X >= field.Right() || p.Bounds.Bottom() <= field.Y || p.Bounds.Y >= field.Bottom() {
				continue
			}
			count++
		}
		return count
	}
	display := clickField("表显示名")
	if err := driver.SelectText(0, 2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if selectionBands(display.Bounds) == 0 {
		t.Fatal("选中文本后没有绘制选区高亮")
	}

	clickField("表注释")
	if bands := selectionBands(display.Bounds); bands != 0 {
		t.Fatalf("点击另一个文本框后，之前的选区仍高亮（%d 处）", bands)
	}
}

func TestDetailFieldNameSearchFiltersRows(t *testing.T) {
	m, err := OpenPath(writeSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.addField("E1")
	m.openTab(selEntity, "E1")
	driver, err := app.NewDriver(desktop.Configure(ui.NewPage(ui.PageConfig{View: m.View}), app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	var search gfx.Hit
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "搜索字段名称" {
			search = h
			break
		}
	}
	if search.ID.IsZero() {
		t.Fatal("右侧栏没有字段名称搜索框")
	}
	if err := driver.Click(search.Bounds.X+search.Bounds.Width/2, search.Bounds.Y+search.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("NEW"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.detailFieldQuery != "NEW" {
		t.Fatalf("搜索框未写入查询: %q", m.detailFieldQuery)
	}
	codes := 0
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "字段代码" {
			codes++
		}
	}
	if codes != 1 {
		t.Fatalf("过滤后应只有 1 行字段，实际 %d", codes)
	}
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("不存在"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	noMatch := false
	for _, tx := range driver.Snapshot().Texts {
		if tx.Value == "没有匹配的字段" {
			noMatch = true
			break
		}
	}
	if !noMatch {
		var texts []string
		for _, tx := range driver.Snapshot().Texts {
			texts = append(texts, tx.Value)
		}
		t.Fatalf("无匹配时应提示「没有匹配的字段」，query=%q texts=%v", m.detailFieldQuery, texts)
	}
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "字段代码" {
			t.Fatal("无匹配时不应显示字段行")
		}
	}
	var clear gfx.Hit
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "清除搜索" {
			clear = h
			break
		}
	}
	if clear.ID.IsZero() {
		t.Fatal("搜索框右侧缺少清除按钮")
	}
	if err := driver.Click(clear.Bounds.X+clear.Bounds.Width/2, clear.Bounds.Y+clear.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.detailFieldQuery != "" {
		t.Fatalf("点清除后查询未清空: %q", m.detailFieldQuery)
	}
	codes = 0
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "字段代码" {
			codes++
		}
	}
	if codes != 2 {
		t.Fatalf("清空后应恢复 2 行字段，实际 %d", codes)
	}
}

func TestFieldHighlightFollowsFieldSearch(t *testing.T) {
	m := New()
	if m.fieldHighlighted("USER_ID", "用户ID") {
		t.Fatal("没有搜索词时不应高亮字段")
	}
	m.fieldQuery = "user_id"
	if !m.fieldHighlighted("USER_ID", "用户ID") {
		t.Fatal("中间栏搜索字段应高亮右侧代码匹配的字段")
	}
	m.fieldQuery = "Name"
	if !m.fieldHighlighted("DefKey", "User_Name") {
		t.Fatal("字段名称匹配也应高亮，且不区分大小写")
	}
	if m.fieldHighlighted("ORDER_NO", "订单号") {
		t.Fatal("不匹配的字段不应高亮")
	}
	if !m.fieldNameMatches("ORDER_NO", "订单号") {
		t.Fatal("中间栏搜索不应过滤右侧字段行，只应高亮")
	}
	m.detailFieldQuery = "name"
	if m.fieldHighlighted("USER_ID", "用户ID") {
		t.Fatal("右侧字段名称搜索优先于中间栏搜索")
	}
	if !m.fieldHighlighted("DefKey", "User_Name") {
		t.Fatal("右侧字段名称搜索命中的字段应高亮")
	}
	m.detailFieldQuery = ""
	m.fieldQuery = "  "
	if m.fieldHighlighted("USER_ID", "用户ID") {
		t.Fatal("清空搜索词后不应继续高亮")
	}
}

func TestRevealFieldRectScrollsOnce(t *testing.T) {
	m := New()
	area := &ui.ScrollState{Offset: 40, Viewport: 300, Content: 3000}
	viewport := gfx.Rect{X: 500, Y: 100, Width: 700, Height: 300}
	row := gfx.Rect{Y: 700, Height: 36}
	m.fieldScrollArmed = true
	if !m.revealFieldRect(area, viewport, row) {
		t.Fatal("视口下方的匹配字段应算出滚动偏移")
	}
	want := float32(40 + (700 - 100) - 10)
	if !m.fieldScrollPendingSet || m.fieldScrollPending != want {
		t.Fatalf("待应用偏移 = %v（set=%v），期望 %v", m.fieldScrollPending, m.fieldScrollPendingSet, want)
	}
	if m.fieldScrollArmed {
		t.Fatal("滚动一次后应解除自动定位，保留用户后续滚动")
	}
	m.fieldScrollPendingSet = false
	if m.revealFieldRect(area, viewport, row) || m.fieldScrollPendingSet {
		t.Fatal("解除后不应再次自动滚动")
	}
	m.fieldScrollArmed = true
	area.Offset = 600
	if m.revealFieldRect(area, viewport, gfx.Rect{Y: 300, Height: 36}) || m.fieldScrollPendingSet {
		t.Fatal("已在视口内的匹配字段不应改变滚动位置")
	}
	m.fieldScrollArmed = true
	if !m.revealFieldRect(area, viewport, gfx.Rect{Y: 100, Height: 36}) {
		t.Fatal("视口上方的匹配字段应向上滚动")
	}
	if m.fieldScrollPending >= 600 {
		t.Fatalf("向上回滚的偏移 = %v，应小于 600", m.fieldScrollPending)
	}
}

func TestFieldSearchHighlightsAndRevealsRightDetailField(t *testing.T) {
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
	target := base
	target.ID, target.DefKey, target.DefName = "FXT", "TARGET_COL", "目标列"
	e.Fields = append(e.Fields, &target)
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
	closeColor := func(a, b float32) bool {
		d := a - b
		if d < 0 {
			d = -d
		}
		return d <= 0.02
	}
	bar := fieldHighlightBar(gfx.LightTheme())
	highlightBoxes := func() []gfx.Rect {
		var boxes []gfx.Rect
		for _, p := range driver.Snapshot().Primitives {
			c := p.Color
			if !closeColor(c.Red, bar.Red) || !closeColor(c.Green, bar.Green) || !closeColor(c.Blue, bar.Blue) || !closeColor(c.Alpha, bar.Alpha) {
				continue
			}
			r := p.Bounds
			if r.Width <= 0 || r.Height <= 0 {
				minX, minY := p.Points[0].X, p.Points[0].Y
				maxX, maxY := minX, minY
				for _, pt := range p.Points[1:] {
					minX, maxX = min(minX, pt.X), max(maxX, pt.X)
					minY, maxY = min(minY, pt.Y), max(maxY, pt.Y)
				}
				r = gfx.Rect{X: minX, Y: minY, Width: maxX - minX, Height: maxY - minY}
			}
			boxes = append(boxes, r)
		}
		return boxes
	}
	if got := highlightBoxes(); len(got) != 0 {
		t.Fatalf("未搜索字段时右侧不应有高亮，实际 %d 个高亮图元", len(got))
	}
	var search gfx.Hit
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == "搜索字段" {
			search = h
			break
		}
	}
	if search.ID.IsZero() {
		t.Fatal("中间栏没有「搜索字段」输入框")
	}
	if err := driver.Click(search.Bounds.X+search.Bounds.Width/2, search.Bounds.Y+search.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("TARGET_COL"); err != nil {
		t.Fatal(err)
	}
	// Scrolling the pane asks for the next frame, as the window would show.
	if err := driver.Advance(time.Second); err != nil {
		t.Fatal(err)
	}
	if m.fieldQuery != "TARGET_COL" {
		t.Fatalf("中间栏搜索词未写入：%q", m.fieldQuery)
	}
	snapshot := driver.Snapshot()
	found := false
	for _, r := range highlightBoxes() {
		// The matched field sits at the bottom of a long table: its accent bar
		// only paints (and so is in the frame) once the pane scrolled to it.
		if r.Height > 20 && r.Y >= 0 && r.Y+r.Height <= float32(snapshot.Height) && r.X > 300 {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("搜索字段后右侧未定位并高亮匹配字段（可能未滚动到可见区域）")
	}
}

const diagramSamplePDMA = `{
  "name": "关系图示例", "describe": "", "avatar": "", "version": "4.7.0",
  "createdTime": "", "updatedTime": "", "dbConns": [],
  "profile": {"default": {"db": "DB-MYSQL", "entityInitFields": []}, "dataTypeSupports": [{"defKey": "MYSQL", "id": "DB-MYSQL"}]},
  "entities": [
    {"defKey": "T_ORDER", "defName": "订单", "comment": "订单表", "fields": [
      {"defKey": "ORDER_ID", "defName": "订单号", "type": "VARCHAR2", "len": "32", "primaryKey": true, "notNull": true, "id": "F1"},
      {"defKey": "STATUS", "defName": "状态", "type": "VARCHAR2", "len": "8", "id": "F2"},
      {"defKey": "CREATED_AT", "defName": "创建时间", "type": "DATE", "id": "F5", "hideInGraph": true}
    ], "correlations": [], "id": "E1", "type": "P"},
    {"defKey": "T_ITEM", "defName": "明细", "comment": "", "fields": [
      {"defKey": "ITEM_ID", "defName": "明细号", "type": "VARCHAR2", "len": "32", "primaryKey": true, "id": "F3"},
      {"defKey": "ORDER_ID", "defName": "订单号", "type": "VARCHAR2", "len": "32", "id": "F4"}
    ], "correlations": [], "id": "E2", "type": "P"}
  ],
  "views": [], "dicts": [], "viewGroups": [], "dataTypeMapping": {"mappings": []}, "domains": [],
  "diagrams": [{"defKey": "DG", "defName": "订单关系图", "comment": "订单与明细", "id": "DG1", "relationType": "field",
    "canvasData": {"cells": [
      {"id": "c1", "shape": "table", "position": {"x": 100, "y": 100}, "size": {"width": 360, "height": 120}, "originKey": "E1", "count": 0},
      {"id": "c2", "shape": "table", "position": {"x": 600, "y": 160}, "size": {"width": 340, "height": 100}, "originKey": "E2"},
      {"id": "r1", "shape": "erdRelation", "source": {"cell": "c1", "port": "F2%out"}, "target": {"cell": "c2", "port": "F4%in"}, "relation": "1:n",
        "labels": [{"attrs": {"text": {"text": "包含"}}, "position": {"distance": 0.5}}]}
    ]}}
  ]}`

func writeDiagramSample(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "diagram.pdma.json")
	if err := os.WriteFile(path, []byte(diagramSamplePDMA), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func snapshotLabels(driver *app.Driver) map[string]bool {
	out := map[string]bool{}
	for _, l := range driver.Snapshot().Labels {
		out[l.Value] = true
	}
	return out
}

func snapshotHit(driver *app.Driver, label string) (gfx.Hit, bool) {
	for _, h := range driver.Snapshot().Hits {
		if !h.IsLabel && h.Label == label {
			return h, true
		}
	}
	return gfx.Hit{}, false
}

func TestDiagramViewerRendersAndOpensEntity(t *testing.T) {
	m, err := OpenPath(writeDiagramSample(t))
	if err != nil {
		t.Fatal(err)
	}
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	row, ok := snapshotHit(driver, "选择 订单关系图")
	if !ok {
		t.Fatal("中间栏找不到关系图条目")
	}
	if err := driver.Click(row.Bounds.X+row.Bounds.Width/2, row.Bounds.Y+row.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	labels := snapshotLabels(driver)
	for _, want := range []string{
		"订单关系图", "T_ORDER[订单]", "T_ITEM[明细]", "ORDER_ID", "STATUS", "ITEM_ID",
		"PK", "FK", "1", "n", "包含", "2 张表 · 1 条关系",
	} {
		if !labels[want] {
			t.Fatalf("关系图画布缺少文字 %q；已有：%v", want, labels)
		}
	}
	if labels["CREATED_AT"] {
		t.Fatal("hideInGraph 的字段不应画在关系图上")
	}
	canvasHit, ok := snapshotHit(driver, "关系图画布")
	if !ok {
		t.Fatal("找不到关系图画布控件")
	}
	_ = canvasHit
	v := m.diagView
	if v.zoom <= 0 || v.rect.Width <= 0 {
		t.Fatalf("关系图未完成布局与适配: zoom=%v rect=%+v", v.zoom, v.rect)
	}
	if v.zoom != 1 {
		t.Fatalf("小图应适配为 100%%，实际 %v", v.zoom)
	}
	// Clicking the first table opens its entity tab.
	sc := m.sceneByID("DG1")
	if len(sc.tables) != 2 {
		t.Fatalf("场景表节点数量错误: %d", len(sc.tables))
	}
	tb := sc.tables[0]
	cx := v.rect.X + v.panX + (tb.x+tb.w/2)*v.zoom
	cy := v.rect.Y + v.panY + (tb.y+tb.h/2)*v.zoom
	if err := driver.Click(cx, cy); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.diagSelKind != "table" || m.diagSelID != tb.cellID {
		t.Fatalf("单击表节点应选中它，实际 %q %q", m.diagSelKind, m.diagSelID)
	}
	if tab := m.activeTabRef(); tab.Kind != selDiagram {
		t.Fatalf("单击表节点不应切换标签: %+v", tab)
	}
	if err := driver.DoubleClick(cx, cy); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if tab := m.activeTabRef(); tab.Kind != selEntity || tab.ID != "E1" {
		t.Fatalf("双击表节点应打开实体标签页，实际 %+v", tab)
	}
}

func TestDiagramPanZoomControls(t *testing.T) {
	m, err := OpenPath(writeDiagramSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.openTab(selDiagram, "DG1")
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	for i := 0; i < 3; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	baseZoom := m.diagView.zoom
	if baseZoom <= 0 {
		t.Fatal("关系图未适配")
	}
	clickButton := func(label string) {
		t.Helper()
		h, ok := snapshotHit(driver, label)
		if !ok {
			t.Fatalf("找不到按钮 %q", label)
		}
		if err := driver.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	clickButton("放大")
	if m.diagView.zoom <= baseZoom {
		t.Fatalf("点「放大」后缩放应增大: %v -> %v", baseZoom, m.diagView.zoom)
	}
	clickButton("放大")
	clickButton("缩小")
	clickButton("适应画布")
	if diff := m.diagView.zoom - baseZoom; diff > 0.001 || diff < -0.001 {
		t.Fatalf("「适应画布」应回到初始缩放: %v -> %v", baseZoom, m.diagView.zoom)
	}
	// Wheel zooms around the pointer.
	rect := m.diagView.rect
	cx, cy := rect.X+rect.Width/2, rect.Y+rect.Height/2
	if err := driver.Scroll(gfx.ScrollEvent{X: cx, Y: cy, DeltaY: -120, Precise: true}); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if m.diagView.zoom <= baseZoom {
		t.Fatalf("向上滚轮应放大视图: %v -> %v", baseZoom, m.diagView.zoom)
	}
	// Dragging empty canvas pans the view and opens no tab.
	panX, panY := m.diagView.panX, m.diagView.panY
	startX, startY := rect.X+rect.Width-40, rect.Y+rect.Height-40
	if err := driver.Press(startX, startY, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(startX-70, startY-30); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(startX-70, startY-30, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if diff := m.diagView.panX - panX; diff > -69 || diff < -71 {
		t.Fatalf("拖动应平移画布 x: %v -> %v", panX, m.diagView.panX)
	}
	if diff := m.diagView.panY - panY; diff > -29 || diff < -31 {
		t.Fatalf("拖动应平移画布 y: %v -> %v", panY, m.diagView.panY)
	}
	if tab := m.activeTabRef(); tab.Kind != selDiagram {
		t.Fatalf("拖动平移不应打开其它标签: %+v", tab)
	}
}

func TestDiagramEditAddMoveRelationAndSave(t *testing.T) {
	path := writeDiagramSample(t)
	m, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	clickLabel := func(label string) {
		t.Helper()
		h, ok := snapshotHit(driver, label)
		if !ok {
			t.Fatalf("找不到可点击项 %q", label)
		}
		if err := driver.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < 2; i++ {
			if err := driver.Pump(); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	// Create a new diagram from the navigation category header.
	clickLabel("新建关系图")
	if len(m.diagrams) != 2 {
		t.Fatalf("新建关系图后数量应为 2，实际 %d", len(m.diagrams))
	}
	dg := m.diagrams[1]
	if tab := m.activeTabRef(); tab.Kind != selDiagram || tab.ID != dg.ID {
		t.Fatalf("新建后应打开新关系图标签，实际 %+v", tab)
	}
	if !m.dirty {
		t.Fatal("新建关系图应标记为已修改")
	}
	// Rename it through the detail text field.
	if h, ok := snapshotHit(driver, "关系图名称"); !ok {
		t.Fatal("找不到关系图名称输入框")
	} else if err := driver.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.SelectText(0, 1<<20); err != nil {
		t.Fatal(err)
	}
	if err := driver.Type("订单ER"); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	if dg.DefName != "订单ER" {
		t.Fatalf("修改关系图名称未写回: %q", dg.DefName)
	}

	// Add two tables through the modal.
	clickLabel("添加表")
	clickLabel("添加表 T_ORDER[订单]")
	if len(dg.Canvas.Cells) != 1 || dg.Canvas.Cells[0].Shape != "table" || dg.Canvas.Cells[0].OriginKey != "E1" {
		t.Fatalf("添加第一张表失败: %+v", dg.Canvas.Cells)
	}
	clickLabel("添加表")
	clickLabel("添加表 T_ITEM[明细]")
	if len(dg.Canvas.Cells) != 2 || dg.Canvas.Cells[1].OriginKey != "E2" {
		t.Fatalf("添加第二张表失败: %+v", dg.Canvas.Cells)
	}

	// Drag the first table node: its cell position changes and the document
	// becomes dirty.
	v := m.diagView
	if v.zoom <= 0 {
		t.Fatal("关系图未适配")
	}
	orderCell := &dg.Canvas.Cells[0]
	x0, y0 := orderCell.Position.X, orderCell.Position.Y
	// Pick a point inside the first node that the second (shifted) node does
	// not cover.
	wx, wy := x0+10, y0+10
	sx := v.rect.X + v.panX + wx*v.zoom
	sy := v.rect.Y + v.panY + wy*v.zoom
	if err := driver.Press(sx, sy, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	if err := driver.Move(sx+60, sy+40); err != nil {
		t.Fatal(err)
	}
	if err := driver.Release(sx+60, sy+40, gfx.PointerButtonPrimary); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	wantX := float32(math.Round(float64(x0 + 60/v.zoom)))
	wantY := float32(math.Round(float64(y0 + 40/v.zoom)))
	if orderCell.Position.X != wantX || orderCell.Position.Y != wantY {
		t.Fatalf("拖动表节点位置错误: (%v,%v) -> (%v,%v)，期望 (%v,%v)",
			x0, y0, orderCell.Position.X, orderCell.Position.Y, wantX, wantY)
	}
	if m.diagSelKind != "table" || m.diagSelID != orderCell.ID {
		t.Fatalf("拖动后应选中该表节点: %q %q", m.diagSelKind, m.diagSelID)
	}

	// Add a relation between the two tables (defaults: first two tables and
	// their primary keys).
	clickLabel("添加关系")
	clickLabel("确定添加")
	if len(dg.Canvas.Cells) != 3 {
		t.Fatalf("添加关系后应有 3 个单元格，实际 %d", len(dg.Canvas.Cells))
	}
	relCell := dg.Canvas.Cells[2]
	if relCell.Shape != "erdRelation" || relCell.Relation != "1:n" || relCell.Source.Cell != dg.Canvas.Cells[0].ID || relCell.Target.Cell != dg.Canvas.Cells[1].ID {
		t.Fatalf("新关系单元格内容错误: %+v", relCell)
	}
	if !strings.Contains(relCell.Source.Port, "F1%out") || !strings.Contains(relCell.Target.Port, "F3%in") {
		t.Fatalf("新关系应连接两张表的主键字段: %+v", relCell)
	}
	if m.diagSelKind != "edge" || m.diagSelID != relCell.ID {
		t.Fatalf("添加关系后应选中新关系: %q %q", m.diagSelKind, m.diagSelID)
	}
	// Change its relation type through the model action the toolbar Select uses.
	m.setDiagramEdgeRelation(dg, relCell.ID, "n:1")
	if got := dg.Canvas.Cells[2].Relation; got != "n:1" {
		t.Fatalf("修改关系类型失败: %q", got)
	}
	m.undo()
	// Undo restored the project from JSON; locate the new diagram again.
	if len(m.diagrams) != 2 {
		t.Fatalf("撤回后关系图数量错误: %d", len(m.diagrams))
	}
	dg = m.diagrams[1]
	if got := dg.Canvas.Cells[2].Relation; got != "1:n" {
		t.Fatalf("撤回修改关系类型后应恢复 1:n，实际 %q", got)
	}
	_ = driver.Paint()

	// Open the diagram again and delete the selected relation via the toolbar.
	m.openTab(selDiagram, dg.ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	m.selectDiagramCell("edge", dg.Canvas.Cells[2].ID)
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	clickLabel("删除关系")
	if len(dg.Canvas.Cells) != 2 {
		t.Fatalf("删除关系后应剩 2 个单元格，实际 %d", len(dg.Canvas.Cells))
	}
	// Add it again for the saved file.
	clickLabel("添加关系")
	clickLabel("确定添加")
	if len(dg.Canvas.Cells) != 3 {
		t.Fatalf("重新添加关系失败: %d", len(dg.Canvas.Cells))
	}

	// Save and verify the new diagram, cells and edits are in the file.
	if err := m.saveFile(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	diags, _ := doc["diagrams"].([]any)
	if len(diags) != 2 {
		t.Fatalf("保存后 diagrams 应有 2 项，实际 %v", diags)
	}
	saved := diags[1].(map[string]any)
	if saved["defName"] != "订单ER" {
		t.Fatalf("保存的关系图名称错误: %v", saved["defName"])
	}
	savedCells := saved["canvasData"].(map[string]any)["cells"].([]any)
	if len(savedCells) != 3 {
		t.Fatalf("保存的关系图单元格数量错误: %d", len(savedCells))
	}
	first := savedCells[0].(map[string]any)
	if _, ok := first["position"]; !ok {
		t.Fatal("保存后表节点缺少 position")
	}
	if _, ok := first["size"]; !ok {
		t.Fatal("保存后表节点缺少 size")
	}
	reopened, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(reopened.diagrams) != 2 || len(reopened.diagrams[1].Canvas.Cells) != 3 {
		t.Fatalf("重新打开后关系图未保留: %d 图, 单元格 %v", len(reopened.diagrams), reopened.diagrams[1].Canvas.Cells)
	}
	if got := reopened.diagrams[1].Canvas.Cells[2].Relation; got != "1:n" {
		t.Fatalf("重新打开后关系类型错误: %q", got)
	}
}

func TestDiagramDeleteNodeCascadeAndDiagramUndo(t *testing.T) {
	m, err := OpenPath(writeDiagramSample(t))
	if err != nil {
		t.Fatal(err)
	}
	m.openTab(selDiagram, "DG1")
	page := ui.NewPage(ui.PageConfig{View: m.View})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	for i := 0; i < 2; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	dg := m.diagramByID("DG1")
	if dg == nil || len(dg.Canvas.Cells) != 3 {
		t.Fatalf("示例关系图解析错误: %+v", dg)
	}
	// Select the first table node and delete it: its relation goes too.
	v := m.diagView
	cell0 := dg.Canvas.Cells[0]
	cx := v.rect.X + v.panX + (cell0.Position.X+cell0.Size.Width/2)*v.zoom
	cy := v.rect.Y + v.panY + (cell0.Position.Y+cell0.Size.Height/2)*v.zoom
	if err := driver.Click(cx, cy); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	h, ok := snapshotHit(driver, "删除表节点")
	if !ok {
		t.Fatal("选中表节点后应出现「删除表节点」按钮")
	}
	if err := driver.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if len(dg.Canvas.Cells) != 1 || dg.Canvas.Cells[0].ID != "c2" {
		t.Fatalf("删除表节点应同时删除相连关系，剩余 %+v", dg.Canvas.Cells)
	}
	if m.diagSelKind != "" {
		t.Fatalf("删除后应清除选择: %q", m.diagSelKind)
	}
	m.undo()
	dg = m.diagramByID("DG1")
	if dg == nil || len(dg.Canvas.Cells) != 3 {
		t.Fatalf("撤回后关系图应恢复 3 个单元格，实际 %+v", dg)
	}
	// Delete the whole diagram with the confirm-then-delete button.
	m.openTab(selDiagram, "DG1")
	for i := 0; i < 2; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	del, ok := snapshotHit(driver, "删除关系图")
	if !ok {
		t.Fatal("找不到「删除关系图」按钮")
	}
	if err := driver.Click(del.Bounds.X+del.Bounds.Width/2, del.Bounds.Y+del.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	if err := driver.Pump(); err != nil {
		t.Fatal(err)
	}
	confirm, ok := snapshotHit(driver, "确认")
	if !ok {
		t.Fatal("第一下删除后应显示「确认」")
	}
	if err := driver.Click(confirm.Bounds.X+confirm.Bounds.Width/2, confirm.Bounds.Y+confirm.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	if len(m.diagrams) != 0 {
		t.Fatalf("确认删除后关系图应清空，实际 %d", len(m.diagrams))
	}
	if tab := m.activeTabRef(); tab.Kind == selDiagram && tab.ID == "DG1" {
		t.Fatal("删除后应关闭该关系图标签")
	}
	m.undo()
	if len(m.diagrams) != 1 || m.diagrams[0].ID != "DG1" {
		t.Fatalf("撤回删除后应恢复关系图，实际 %+v", m.diagrams)
	}
}

func TestDiagramRoundTripPreservesUnknown(t *testing.T) {
	raw := strings.Replace(diagramSamplePDMA,
		`{"id": "c1", "shape": "table", "position": {"x": 100, "y": 100}, "size": {"width": 360, "height": 120}, "originKey": "E1", "count": 0}`,
		`{"id": "c1", "shape": "table", "position": {"x": 100, "y": 100}, "size": {"width": 360, "height": 120, "minHeight": 20}, "originKey": "E1", "count": 0, "fillColor": "#DDE5FF", "ports": {"groups": {"in": {"position": {"name": "left"}}}}}`,
		1)
	raw = strings.Replace(raw,
		`"relation": "1:n",
        "labels": [{"attrs": {"text": {"text": "包含"}}, "position": {"distance": 0.5}}]}`,
		`"relation": "1:n", "vertices": [{"x": 300, "y": 90}], "fillColor": "#ACDAFC", "router": {"name": "manhattan"}, "connector": {"name": "normal"}, "attrs": {"line": {"strokeDasharray": ""}},
        "labels": [{"attrs": {"text": {"text": "包含"}, "rect": {}}, "position": {"distance": 0.394, "offset": 9.4, "angle": 0}}]}`,
		1)
	path := filepath.Join(t.TempDir(), "unknown.pdma.json")
	if err := os.WriteFile(path, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := OpenPath(path)
	if err != nil {
		t.Fatal(err)
	}
	// Touch the diagram as the editor would, then save.
	dg := m.diagramByID("DG1")
	if dg == nil {
		t.Fatal("关系图未解析")
	}
	dg.DefName = "改名后的关系图"
	m.markDirty()
	if err := m.saveFile(path); err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(saved, &doc); err != nil {
		t.Fatal(err)
	}
	cells := doc["diagrams"].([]any)[0].(map[string]any)["canvasData"].(map[string]any)["cells"].([]any)
	if len(cells) != 3 {
		t.Fatalf("保存后单元格数量错误: %d", len(cells))
	}
	c1 := cells[0].(map[string]any)
	if c1["fillColor"] != "#DDE5FF" {
		t.Fatalf("表节点 fillColor 丢失: %v", c1)
	}
	if _, ok := c1["ports"]; !ok {
		t.Fatalf("表节点 ports 丢失: %v", c1)
	}
	if got := c1["size"].(map[string]any)["minHeight"]; got != float64(20) {
		t.Fatalf("size.minHeight 丢失: %v", c1["size"])
	}
	r1 := cells[2].(map[string]any)
	for _, key := range []string{"router", "connector", "attrs", "vertices"} {
		if _, ok := r1[key]; !ok {
			t.Fatalf("关系单元格 %s 丢失: %v", key, r1)
		}
	}
	label := r1["labels"].([]any)[0].(map[string]any)
	pos := label["position"].(map[string]any)
	if pos["offset"] != 9.4 || pos["angle"] != float64(0) || pos["distance"] != 0.394 {
		t.Fatalf("关系标签 position 未完整保留: %v", pos)
	}
	if _, ok := label["attrs"].(map[string]any)["rect"]; !ok {
		t.Fatalf("关系标签 attrs.rect 丢失: %v", label)
	}
}

func TestPinnedTabsSurviveFileSwitch(t *testing.T) {
	dir := t.TempDir()
	prefs := filepath.Join(dir, "pdma-files.json")
	a := filepath.Join(dir, "a.pdma.json")
	b := filepath.Join(dir, "b.pdma.json")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte(samplePDMA), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m := NewWithPrefs(prefs)
	if err := m.openFile(a); err != nil {
		t.Fatal(err)
	}
	entity := tabRef{Kind: selEntity, ID: "E1"}
	dict := tabRef{Kind: selDict, ID: "D1"}
	m.openTab(entity.Kind, entity.ID)
	m.openTab(dict.Kind, dict.ID)
	m.setTabPinned(dict, true)
	m.activateTab(1)

	// Switching to another file starts it with only the overview tab.
	if err := m.openFile(b); err != nil {
		t.Fatal(err)
	}
	if len(m.tabs) != 1 || m.tabs[0].Kind != selOverview {
		t.Fatalf("other file should start with overview only: %+v", m.tabs)
	}

	// Coming back restores the tabs, the active one and the pinned flag.
	if err := m.openFile(a); err != nil {
		t.Fatal(err)
	}
	if len(m.tabs) != 3 || m.tabs[1].Kind != selEntity || m.tabs[2].Kind != selDict {
		t.Fatalf("tabs after switching back = %+v", m.tabs)
	}
	if !m.tabs[2].Pinned {
		t.Fatalf("pinned tab lost after switching files: %+v", m.tabs)
	}
	if m.activeTab != 1 {
		t.Fatalf("active tab after switching back = %d, want 1", m.activeTab)
	}

	// The sessions are persisted per file: leave on b and restart, then switch
	// to a — the pinned tab is still there.
	if err := m.openFile(b); err != nil {
		t.Fatal(err)
	}
	m.OnClosed()
	m2 := NewWithPrefs(prefs)
	if m2.path != b || len(m2.tabs) != 1 {
		t.Fatalf("restart should reopen b with overview: path=%q tabs=%+v", m2.path, m2.tabs)
	}
	if err := m2.openFile(a); err != nil {
		t.Fatal(err)
	}
	if len(m2.tabs) != 3 || !m2.tabs[2].Pinned || m2.tabs[2].Kind != selDict {
		t.Fatalf("pinned tab not persisted across restart: %+v", m2.tabs)
	}

	// Restarting on a restores its tabs from the saved session directly.
	m3 := NewWithPrefs(prefs)
	if err := m3.openFile(a); err != nil {
		t.Fatal(err)
	}
	m3.OnClosed()
	m4 := NewWithPrefs(prefs)
	if m4.path != a || len(m4.tabs) != 3 || !m4.tabs[2].Pinned || m4.activeTab != 1 {
		t.Fatalf("restart on a lost pinned tab: path=%q tabs=%+v active=%d", m4.path, m4.tabs, m4.activeTab)
	}

	// Tabs whose item no longer exists in the file are dropped on restore.
	m4.tabs = []tabRef{{Kind: selOverview}, {Kind: selEntity, ID: "MISSING"}, dict}
	m4.activeTab = 2
	if err := m4.openFile(b); err != nil {
		t.Fatal(err)
	}
	if err := m4.openFile(a); err != nil {
		t.Fatal(err)
	}
	if len(m4.tabs) != 2 || m4.tabs[1].Kind != selDict || m4.activeTab != 1 {
		t.Fatalf("missing tab should be dropped: %+v active=%d", m4.tabs, m4.activeTab)
	}
}

func TestOldPrefsTabsStillRestored(t *testing.T) {
	dir := t.TempDir()
	prefsPath := filepath.Join(dir, "pdma-files.json")
	doc := filepath.Join(dir, "old.pdma.json")
	if err := os.WriteFile(doc, []byte(samplePDMA), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.MarshalIndent(prefsState{
		Files:     []string{doc},
		LastFile:  doc,
		Tabs:      []tabRef{{Kind: selOverview}, {Kind: selEntity, ID: "E1"}, {Kind: selDict, ID: "D1", Pinned: true}},
		ActiveTab: 1,
	}, "", "  ")
	if err := os.WriteFile(prefsPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	m := NewWithPrefs(prefsPath)
	if len(m.tabs) != 3 || !m.tabs[2].Pinned || m.activeTab != 1 {
		t.Fatalf("old prefs tabs not restored: %+v active=%d", m.tabs, m.activeTab)
	}
}

func TestPinnedTabKeptWhenSwitchingFilesInUI(t *testing.T) {
	dir := t.TempDir()
	a := filepath.Join(dir, "a.pdma.json")
	b := filepath.Join(dir, "b.pdma.json")
	for _, p := range []string{a, b} {
		if err := os.WriteFile(p, []byte(samplePDMA), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	m, err := OpenPath(a)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.openFile(b); err != nil {
		t.Fatal(err)
	}
	if err := m.openFile(a); err != nil {
		t.Fatal(err)
	}
	m.openTab(selEntity, "E1")
	m.openTab(selDict, "D1")
	m.setTabPinned(tabRef{Kind: selDict, ID: "D1"}, true)
	driver, err := app.NewDriver(desktop.Configure(ui.NewPage(ui.PageConfig{View: m.View}), app.Config{Title: "Pdma", Width: 1360, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	findHit := func(label string) (gfx.Hit, bool) {
		t.Helper()
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
		for _, h := range driver.Snapshot().Hits {
			if !h.IsLabel && h.Label == label {
				return h, true
			}
		}
		return gfx.Hit{}, false
	}
	clickHit := func(label string) {
		t.Helper()
		h, ok := findHit(label)
		if !ok {
			t.Fatalf("找不到控件 %q", label)
		}
		if err := driver.Click(h.Bounds.X+h.Bounds.Width/2, h.Bounds.Y+h.Bounds.Height/2); err != nil {
			t.Fatal(err)
		}
		if err := driver.Pump(); err != nil {
			t.Fatal(err)
		}
	}
	clickHit("打开文件 b")
	if m.path != b {
		t.Fatalf("未切换到文件 b: %q", m.path)
	}
	if _, ok := findHit("切换到 状态"); ok {
		t.Fatal("文件 b 不应显示文件 a 的标签")
	}
	clickHit("打开文件 a")
	if m.path != a {
		t.Fatalf("未切换回文件 a: %q", m.path)
	}
	if _, ok := findHit("切换到 状态"); !ok {
		t.Fatalf("切回文件 a 后固定的字典标签丢失: tabs=%+v", m.tabs)
	}
	if si := m.tabIndex(tabRef{Kind: selDict, ID: "D1"}); si < 0 || !m.tabs[si].Pinned {
		t.Fatalf("切回文件 a 后固定状态丢失: tabs=%+v", m.tabs)
	}
}
