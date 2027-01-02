package toolbox

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/inputnumber"
)

const (
	toolBase64  = "base64"
	toolIDCard  = "idcard"
	toolCommon  = "common"
	toolBastion = "bastion"
)

type toolDef struct {
	id   string
	name string
	desc string
}

var tools = []toolDef{
	{toolBase64, "Base64 编解码", "编码 / 解码 / 变体解码"},
	{toolIDCard, "中国身份证生成", "按地区、性别、出生日期生成"},
	{toolCommon, "通用信息", "ID 转 IN 条件 / 数据备份 SQL"},
	{toolBastion, "堡垒机连接状态", "OperationsClient 会话与 DBeaver 启动目标"},
}

// Model is the toolbox page (left tool list, right tool content).
type Model struct {
	active       string
	sideSplit    ui.SplitterState
	toolList     []toolDef
	toolDrag     ui.DragState
	targets      map[gfx.ID]string
	prefsPath    string
	wasSplitting bool

	// Base64 tool state.
	b64Text   string
	b64Status string
	b64Err    bool

	// ID card tool state.
	regions         []Province
	provinceNames   []string
	cityNames       []string
	districtNames   []string
	provinceChoices []int
	cityChoices     []int
	districtChoices []int
	provinceIdx     int
	cityIdx         int
	districtIdx     int
	gender          string
	birthYear       int
	birthMonth      int
	birthDay        int
	yearChoices     []int
	monthChoices    []int
	dayChoices      []int
	qty             float64
	qtyInput        *inputnumber.InputNumber
	ids             []string
	copied          map[string]bool
	idsMsg          string

	// Common tool state.
	commonInput          string
	commonResult         string
	bakTableName         string
	bakSQL               string
	autoCopyAfterConvert bool

	// Bastion status tool state.
	bastion          bastionStatus
	bastionLoaded    bool
	bastionClient    string
	bastionRefreshed time.Time
	bastionPaths     *bastionPaths
	bastionProbe     bastionProbe
	bastionInitLog   []string
	bastionInitErr   string

	toaster ui.Toaster
}

// New builds the toolbox page without on-disk preferences.
func New() *Model { return NewWithPrefs("") }

// NewWithPrefs builds the toolbox page and restores the saved tool order and
// sidebar width from prefsPath when present. The topmost tool opens by default.
func NewWithPrefs(prefsPath string) *Model {
	regions := loadRegions()
	now := time.Now()
	m := &Model{
		active:        tools[0].id,
		sideSplit:     ui.SplitterState{Pos: 230},
		toolList:      append([]toolDef(nil), tools...),
		prefsPath:     prefsPath,
		regions:       regions,
		gender:        "男",
		birthYear:     now.Year(),
		birthMonth:    int(now.Month()),
		birthDay:      now.Day(),
		qty:           10,
		copied:        map[string]bool{},
		bastionClient: clientLabelDBX,
	}
	m.provinceNames = make([]string, len(regions))
	m.provinceChoices = make([]int, len(regions))
	for i, p := range regions {
		m.provinceNames[i] = p.Name
		m.provinceChoices[i] = i
	}
	m.provinceIdx = 0
	// Default to 北京市 / 北京市 / 海淀区 when present.
	for i, p := range regions {
		if p.Name == "北京市" {
			m.provinceIdx = i
			break
		}
	}
	m.resetCity(0)
	for i, d := range regions[m.provinceIdx].Cities[m.cityIdx].Districts {
		if d.Name == "海淀区" {
			m.districtIdx = i
			break
		}
	}
	m.yearChoices = make([]int, 0, now.Year()-1900+1)
	for y := now.Year(); y >= 1900; y-- {
		m.yearChoices = append(m.yearChoices, y)
	}
	m.monthChoices = make([]int, 12)
	for i := range m.monthChoices {
		m.monthChoices[i] = i + 1
	}
	m.resetDays()
	m.qtyInput = inputnumber.New().Min(1).Max(500).Step(1).Precision(0).ButtonLabels("减少", "增加")
	m.loadPrefs()
	m.generateIDs()
	return m
}

type toolboxPrefs struct {
	Order                []string `json:"order"`
	SidebarWidth         float32  `json:"sidebarWidth"`
	AutoCopyAfterConvert bool     `json:"autoCopyAfterConvert,omitempty"`
}

func (m *Model) loadPrefs() {
	if len(m.toolList) > 0 {
		m.active = m.toolList[0].id
	}
	if m.prefsPath == "" {
		return
	}
	raw, err := os.ReadFile(m.prefsPath)
	if err != nil {
		return
	}
	var p toolboxPrefs
	if json.Unmarshal(raw, &p) != nil {
		return
	}
	if p.SidebarWidth >= 180 && p.SidebarWidth <= 420 {
		m.sideSplit.Pos = p.SidebarWidth
	}
	m.autoCopyAfterConvert = p.AutoCopyAfterConvert
	if len(p.Order) == 0 {
		return
	}
	byID := make(map[string]toolDef, len(m.toolList))
	for _, t := range m.toolList {
		byID[t.id] = t
	}
	seen := make(map[string]bool, len(m.toolList))
	ordered := make([]toolDef, 0, len(m.toolList))
	for _, id := range p.Order {
		if t, ok := byID[id]; ok && !seen[id] {
			ordered = append(ordered, t)
			seen[id] = true
		}
	}
	for _, t := range m.toolList {
		if !seen[t.id] {
			ordered = append(ordered, t)
		}
	}
	if len(ordered) > 0 {
		m.toolList = ordered
		m.active = ordered[0].id
	}
	if m.active == toolBastion {
		m.refreshBastion()
	}
}

func (m *Model) savePrefs() {
	if m.prefsPath == "" {
		return
	}
	p := toolboxPrefs{SidebarWidth: m.sideSplit.Pos, AutoCopyAfterConvert: m.autoCopyAfterConvert}
	for _, t := range m.toolList {
		p.Order = append(p.Order, t.id)
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return
	}
	if err := os.MkdirAll(filepath.Dir(m.prefsPath), 0o700); err != nil {
		return
	}
	tmp := m.prefsPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return
	}
	_ = os.Rename(tmp, m.prefsPath)
}

func today() time.Time {
	now := time.Now()
	return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
}

func daysInMonth(year, month int) int {
	return time.Date(year, time.Month(month)+1, 0, 0, 0, 0, 0, time.Local).Day()
}

// resetDays rebuilds the day choices for the selected year and month and
// clamps the selected day when the month is shorter.
func (m *Model) resetDays() {
	if m.birthMonth < 1 || m.birthMonth > 12 {
		m.birthMonth = 1
	}
	n := daysInMonth(m.birthYear, m.birthMonth)
	m.dayChoices = make([]int, n)
	for i := range m.dayChoices {
		m.dayChoices[i] = i + 1
	}
	if m.birthDay < 1 {
		m.birthDay = 1
	}
	if m.birthDay > n {
		m.birthDay = n
	}
}

func (m *Model) birthTime() time.Time {
	return time.Date(m.birthYear, time.Month(m.birthMonth), m.birthDay, 0, 0, 0, 0, time.Local)
}

func yearLabel(y int) string   { return fmt.Sprintf("%d年", y) }
func monthLabel(mo int) string { return fmt.Sprintf("%d月", mo) }
func dayLabel(d int) string    { return fmt.Sprintf("%d日", d) }

// resetCity rebuilds the city list for the current province and selects city
// idx, then resets the district list to its first entry.
func (m *Model) resetCity(idx int) {
	p := m.regions[m.provinceIdx]
	if idx < 0 || idx >= len(p.Cities) {
		idx = 0
	}
	m.cityIdx = idx
	m.cityNames = make([]string, len(p.Cities))
	m.cityChoices = make([]int, len(p.Cities))
	for i, c := range p.Cities {
		m.cityNames[i] = c.Name
		m.cityChoices[i] = i
	}
	m.resetDistrict(0)
}

// resetDistrict rebuilds the district list for the current city.
func (m *Model) resetDistrict(idx int) {
	c := m.regions[m.provinceIdx].Cities[m.cityIdx]
	if idx < 0 || idx >= len(c.Districts) {
		idx = 0
	}
	m.districtIdx = idx
	m.districtNames = make([]string, len(c.Districts))
	m.districtChoices = make([]int, len(c.Districts))
	for i, d := range c.Districts {
		m.districtNames[i] = d.Name
		m.districtChoices[i] = i
	}
}

func (m *Model) provinceLabel(i int) string {
	if i < 0 || i >= len(m.provinceNames) {
		return ""
	}
	return m.provinceNames[i]
}

func (m *Model) cityLabel(i int) string {
	if i < 0 || i >= len(m.cityNames) {
		return ""
	}
	return m.cityNames[i]
}

func (m *Model) districtLabel(i int) string {
	if i < 0 || i >= len(m.districtNames) {
		return ""
	}
	return m.districtNames[i]
}

func (m *Model) onProvinceChanged() {
	if m.provinceIdx < 0 {
		m.provinceIdx = 0
	}
	if m.provinceIdx >= len(m.regions) {
		m.provinceIdx = len(m.regions) - 1
	}
	m.resetCity(0)
}

func (m *Model) onCityChanged() {
	m.resetCity(m.cityIdx)
}

func (m *Model) encode() {
	if m.b64Text == "" {
		m.b64Status = "请输入要编码的内容"
		m.b64Err = true
		return
	}
	m.b64Text = encodeBase64(m.b64Text)
	m.b64Status = "编码完成"
	m.b64Err = false
}

func (m *Model) decode(variant bool) {
	var (
		out string
		err error
	)
	if variant {
		out, err = decodeVariant(m.b64Text)
	} else {
		out, err = decodeBase64(m.b64Text)
	}
	if err != nil {
		m.b64Status = err.Error()
		m.b64Err = true
		return
	}
	m.b64Text = out
	if variant {
		m.b64Status = "变体解码完成"
	} else {
		m.b64Status = "解码完成"
	}
	m.b64Err = false
}

func (m *Model) generateIDs() {
	code := m.currentRegionCode()
	count := int(m.qty + 0.5)
	male := m.gender != "女"
	m.ids = generateIDs(code, m.birthTime(), male, count)
	m.copied = map[string]bool{}
	genderLabel := "男"
	if !male {
		genderLabel = "女"
	}
	m.idsMsg = fmt.Sprintf("已生成 %d 个 · %s · %s · %s", len(m.ids), m.regionLabel(), genderLabel, m.birthTime().Format("2006-01-02"))
}

// copyID copies one generated ID and marks its row as copied.
func (m *Model) copyID(id string) {
	if err := app.SetClipboardText(id); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	if m.copied == nil {
		m.copied = map[string]bool{}
	}
	m.copied[id] = true
	m.toaster.Show("已复制", id, ui.ToastSuccess)
}

func (m *Model) canDropTool(source, target gfx.ID) bool {
	if source == target {
		return false
	}
	_, okS := m.targets[source]
	_, okT := m.targets[target]
	return okS && okT
}

func (m *Model) dropTool(source, target gfx.ID) {
	srcID, okS := m.targets[source]
	dstID, okT := m.targets[target]
	if !okS || !okT || srcID == dstID {
		return
	}
	srcIdx, dstIdx := -1, -1
	for i, tool := range m.toolList {
		if tool.id == srcID {
			srcIdx = i
		}
		if tool.id == dstID {
			dstIdx = i
		}
	}
	if srcIdx < 0 || dstIdx < 0 {
		return
	}
	item := m.toolList[srcIdx]
	after := srcIdx < dstIdx
	m.toolList = append(m.toolList[:srcIdx], m.toolList[srcIdx+1:]...)
	insertAt := -1
	for i, tool := range m.toolList {
		if tool.id == dstID {
			insertAt = i
			break
		}
	}
	if insertAt < 0 {
		return
	}
	if after {
		insertAt++
	}
	out := make([]toolDef, 0, len(m.toolList)+1)
	out = append(out, m.toolList[:insertAt]...)
	out = append(out, item)
	out = append(out, m.toolList[insertAt:]...)
	m.toolList = out
	m.savePrefs()
}

// AutoCopyAfterConvert reports whether conversion results are copied to the
// clipboard automatically. It is off by default.
func (m *Model) AutoCopyAfterConvert() bool { return m.autoCopyAfterConvert }

// SetAutoCopyAfterConvert stores the automatic copy preference.
func (m *Model) SetAutoCopyAfterConvert(on bool) {
	if m.autoCopyAfterConvert == on {
		return
	}
	m.autoCopyAfterConvert = on
	m.savePrefs()
}

func (m *Model) autoCopy(text, what string) {
	if !m.autoCopyAfterConvert || strings.TrimSpace(text) == "" {
		return
	}
	m.copyText(text, what)
}

func (m *Model) commonToIn() {
	m.commonResult = idsToInCondition(m.commonInput)
	if strings.TrimSpace(m.commonInput) != "" {
		m.autoCopy(m.commonResult, "转换结果")
	}
}

func (m *Model) commonRemoveSpaces() {
	m.commonResult = removeSpacesToInCondition(m.commonInput)
	if strings.TrimSpace(m.commonInput) != "" {
		m.autoCopy(m.commonResult, "转换结果")
	}
}

func (m *Model) commonCommaSplit() {
	m.commonResult = commaSplitToInCondition(m.commonInput)
	if strings.TrimSpace(m.commonInput) != "" {
		m.autoCopy(m.commonResult, "转换结果")
	}
}

func (m *Model) generateBakSQL() {
	if strings.TrimSpace(m.bakTableName) == "" {
		return
	}
	m.bakSQL = backupTableSQL(m.bakTableName, time.Now())
	m.autoCopy(m.bakSQL, "备份 SQL")
}

func (m *Model) copyText(text, success string) {
	if err := app.SetClipboardText(text); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	m.toaster.Show("已复制", success, ui.ToastSuccess)
}

// refreshBastion collects a fresh snapshot of the OperationsClient sessions
// and the DBeaver launcher configuration. It runs only on demand.
func (m *Model) refreshBastion() {
	paths := defaultBastionPaths()
	if m.bastionPaths != nil {
		paths = *m.bastionPaths
	}
	probe := m.bastionProbe
	if probe.Now == nil || probe.Processes == nil || probe.Listeners == nil {
		def := defaultBastionProbe()
		if probe.Now == nil {
			probe.Now = def.Now
		}
		if probe.Processes == nil {
			probe.Processes = def.Processes
		}
		if probe.Listeners == nil {
			probe.Listeners = def.Listeners
		}
	}
	m.bastion = collectBastion(paths, probe)
	m.bastionLoaded = true
	m.bastionRefreshed = m.bastion.CollectedAt
	m.bastionClient = clientLabel(m.bastion.Client.Value)
}

// setBastionClient writes ~/.bastion_tns/client and reloads the panel.
func (m *Model) setBastionClient(value string) {
	value = clientValueFromLabel(value)
	paths := defaultBastionPaths()
	if m.bastionPaths != nil {
		paths = *m.bastionPaths
	}
	if err := writeBastionClient(paths.clientFile, value); err != nil {
		m.toaster.Show("切换失败", err.Error(), ui.ToastError)
		return
	}
	m.refreshBastion()
	m.toaster.Show("已切换为 "+clientLabel(value), "下次堡垒机会话生效", ui.ToastSuccess)
}

// initBastionShim installs the bastion helper scripts and the DBeaver launcher
// stub from the embedded copies, then reloads the panel. It is the 初始化
// action: on a machine that only has DBeaver, this is what turns it into the
// bastion-intercepted entry point.
func (m *Model) initBastionShim() {
	paths := defaultBastionPaths()
	if m.bastionPaths != nil {
		paths = *m.bastionPaths
	}
	rep, err := installBastionShim(paths)
	m.bastionInitLog = rep.Steps
	m.bastionInitErr = ""
	if err != nil {
		m.bastionInitErr = err.Error()
		m.toaster.Show("初始化失败", err.Error(), ui.ToastError)
		m.refreshBastion()
		return
	}
	m.refreshBastion()
	summary := "shim 与 DBeaver 启动器已就绪"
	if rep.Backuped {
		summary = "已更新，旧文件已备份"
	}
	m.toaster.Show("初始化完成", summary, ui.ToastSuccess)
}

// copyAllIDs copies every generated ID and marks every row as copied.
func (m *Model) copyAllIDs() {
	if len(m.ids) == 0 {
		return
	}
	if err := app.SetClipboardText(strings.Join(m.ids, "\n")); err != nil {
		m.toaster.Show("复制失败", err.Error(), ui.ToastError)
		return
	}
	if m.copied == nil {
		m.copied = map[string]bool{}
	}
	for _, id := range m.ids {
		m.copied[id] = true
	}
	m.toaster.Show("已复制全部", fmt.Sprintf("%d 个身份证号", len(m.ids)), ui.ToastSuccess)
}
