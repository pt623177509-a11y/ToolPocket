package toolbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestBase64EncodeDecode(t *testing.T) {
	text := "你好，Viva!\n第二行"
	encoded := encodeBase64(text)
	if encoded != "5L2g5aW977yMVml2YSEK56ys5LqM6KGM" {
		t.Fatalf("encode = %q", encoded)
	}
	got, err := decodeBase64(encoded)
	if err != nil || got != text {
		t.Fatalf("decode = %q, %v", got, err)
	}
	// Whitespace and missing padding are tolerated.
	got, err = decodeBase64(" 5L2g5aW9 \n")
	if err != nil || got != "你好" {
		t.Fatalf("decode 你好 = %q, %v", got, err)
	}
}

func TestDecodeBase64Invalid(t *testing.T) {
	for _, in := range []string{"", "a", "!!!not-base64!!!", "//8="} {
		if _, err := decodeBase64(in); err == nil {
			t.Fatalf("decodeBase64(%q) expected error", in)
		}
	}
}

func TestDecodeVariant(t *testing.T) {
	// Stripping '=' and moving the last two characters to the front yields
	// "aGVsbG8", which decodes to "hello".
	got, err := decodeVariant("VsbG8aG=")
	if err != nil || got != "hello" {
		t.Fatalf("variant decode = %q, %v", got, err)
	}
	if _, err := decodeVariant("a"); err == nil {
		t.Fatal("short input should fail")
	}
}

func TestModelDefaults(t *testing.T) {
	m := New()
	if m.active != toolBase64 {
		t.Fatalf("active = %q", m.active)
	}
	if m.gender != "男" || m.qty != 10 {
		t.Fatalf("gender=%q qty=%v", m.gender, m.qty)
	}
	if m.provinceNames[m.provinceIdx] != "北京市" || m.cityNames[m.cityIdx] != "北京市" || m.districtNames[m.districtIdx] != "海淀区" {
		t.Fatalf("default region = %s / %s / %s",
			m.provinceNames[m.provinceIdx], m.cityNames[m.cityIdx], m.districtNames[m.districtIdx])
	}
	if !m.birthTime().Equal(today()) {
		t.Fatalf("birth date = %v, want %v", m.birthTime(), today())
	}
	if m.currentRegionCode() != "110108" {
		t.Fatalf("region code = %q", m.currentRegionCode())
	}
	if len(m.ids) != 10 {
		t.Fatalf("generated %d ids, want 10", len(m.ids))
	}
	date := today().Format("20060102")
	seen := map[string]bool{}
	for _, id := range m.ids {
		if !validID(id) || len(id) != 18 {
			t.Fatalf("invalid id %q", id)
		}
		if id[:6] != "110108" || id[6:14] != date {
			t.Fatalf("id %q does not match region/date", id)
		}
		if (id[16]-'0')%2 == 0 {
			t.Fatalf("id %q is not male", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestGenerateIDsRegionGenderDate(t *testing.T) {
	// 广东省 / 深圳市 / 南山区 = 440305.
	birth := time.Date(1995, 3, 7, 0, 0, 0, 0, time.Local)
	ids := generateIDs("440305", birth, false, 30)
	if len(ids) != 30 {
		t.Fatalf("count = %d", len(ids))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if len(id) != 18 || !validID(id) {
			t.Fatalf("invalid id %q", id)
		}
		if id[:6] != "440305" || id[6:14] != "19950307" {
			t.Fatalf("id %q region/date mismatch", id)
		}
		if (id[16]-'0')%2 != 0 {
			t.Fatalf("id %q is not female", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %q", id)
		}
		seen[id] = true
	}
}

func TestIDCheckDigit(t *testing.T) {
	// 000000 不是实际行政区代码，仅测试校验位计算。
	const sample = "00000020000101003"
	if got := idCheckDigit(sample); got != 'X' {
		t.Fatalf("check digit = %c, want X", got)
	}
	if !validID(sample + "X") {
		t.Fatal("synthetic sample should have a valid check digit")
	}
}

func TestBirthDateSelectorsClampDay(t *testing.T) {
	m := New()
	m.birthYear, m.birthMonth, m.birthDay = 2024, 2, 29
	m.resetDays()
	if len(m.dayChoices) != 29 || m.birthDay != 29 {
		t.Fatalf("leap Feb days = %d, selected %d", len(m.dayChoices), m.birthDay)
	}
	m.birthYear = 2023
	m.resetDays()
	if len(m.dayChoices) != 28 || m.birthDay != 28 {
		t.Fatalf("non-leap Feb days = %d, selected %d", len(m.dayChoices), m.birthDay)
	}
	m.birthYear, m.birthMonth, m.birthDay = 2026, 1, 31
	m.resetDays()
	m.birthMonth = 4
	m.resetDays()
	if m.birthDay != 30 || len(m.dayChoices) != 30 {
		t.Fatalf("April clamp: day=%d choices=%d", m.birthDay, len(m.dayChoices))
	}
}

func TestMunicipalityCityUsesProvinceName(t *testing.T) {
	m := New()
	if m.regions[m.provinceIdx].Cities[0].Name != "北京市" {
		t.Fatalf("municipality city = %q", m.regions[m.provinceIdx].Cities[0].Name)
	}
	m.gender = "女"
	m.qty = 3.0
	m.generateIDs()
	date := today().Format("20060102")
	if len(m.ids) != 3 || !strings.Contains(m.idsMsg, "女") {
		t.Fatalf("ids=%d msg=%q", len(m.ids), m.idsMsg)
	}
	for _, id := range m.ids {
		if id[6:14] != date || (id[16]-'0')%2 != 0 {
			t.Fatalf("female/today mismatch: %q", id)
		}
	}
}

func TestRegionSelectionChangesCode(t *testing.T) {
	m := New()
	// Find 广东省 / 深圳市 / 南山区.
	for i, p := range m.regions {
		if p.Name != "广东省" {
			continue
		}
		m.provinceIdx = i
		m.onProvinceChanged()
		for j, c := range p.Cities {
			if c.Name != "深圳市" {
				continue
			}
			m.cityIdx = j
			m.onCityChanged()
			for k, d := range c.Districts {
				if d.Name == "南山区" {
					m.districtIdx = k
				}
			}
		}
	}
	if m.currentRegionCode() != "440305" {
		t.Fatalf("selected region code = %q, names %v", m.currentRegionCode(), m.districtNames)
	}
}

func TestCommonIdToInCondition(t *testing.T) {
	in := "1001\r\n\n  \n1002\n 1003 \n"
	if got, want := idsToInCondition(in), "'1001','1002',' 1003 '"; got != want {
		t.Fatalf("idsToInCondition = %q, want %q", got, want)
	}
	if got := idsToInCondition(""); got != "''" {
		t.Fatalf("empty idsToInCondition = %q", got)
	}
}

func TestCommonRemoveSpaces(t *testing.T) {
	in := " 1001 \n\t1002\t\n\n1003\n"
	if got, want := removeSpacesToInCondition(in), "'1001','1002','1003'"; got != want {
		t.Fatalf("removeSpacesToInCondition = %q, want %q", got, want)
	}
}

func TestCommonCommaSplit(t *testing.T) {
	in := " 名称A , 名称B，名称C ,, \n 名称D "
	if got, want := commaSplitToInCondition(in), "'名称A','名称B','名称C','名称D'"; got != want {
		t.Fatalf("commaSplitToInCondition = %q, want %q", got, want)
	}
}

func TestCommonBackupTableSQL(t *testing.T) {
	now := time.Date(2026, 12, 22, 9, 30, 0, 0, time.Local)
	if got, want := backupTableSQL(" t_user ", now), "create table BAK_20261222_09_t_user as select * from t_user;"; got != want {
		t.Fatalf("backupTableSQL = %q, want %q", got, want)
	}
	if got := backupTableSQL("   ", now); got != "" {
		t.Fatalf("empty table backupTableSQL = %q", got)
	}
	m := New()
	m.bakSQL = "keep"
	m.bakTableName = "   "
	m.generateBakSQL()
	if m.bakSQL != "keep" {
		t.Fatalf("empty table name should not overwrite bakSQL, got %q", m.bakSQL)
	}
	m.bakTableName = "t_user"
	m.generateBakSQL()
	if !strings.HasPrefix(m.bakSQL, "create table BAK_") || !strings.HasSuffix(m.bakSQL, "_t_user as select * from t_user;") {
		t.Fatalf("generateBakSQL = %q", m.bakSQL)
	}
}

func TestToolListDragReorder(t *testing.T) {
	m := New()
	if len(m.toolList) != 3 || m.toolList[0].id != toolBase64 {
		t.Fatalf("initial order = %v", m.toolList)
	}
	src, dst := gfx.Item(1), gfx.Item(2)
	m.targets = map[gfx.ID]string{src: toolBase64, dst: toolCommon}
	if !m.canDropTool(src, dst) {
		t.Fatal("canDropTool should allow two different tools")
	}
	m.dropTool(src, dst)
	if m.toolList[0].id != toolIDCard || m.toolList[1].id != toolBase64 || m.toolList[2].id != toolCommon {
		t.Fatalf("order after dropping first before 通用信息 = %v", m.toolList)
	}
	// Moving the last tool to the top puts it first.
	src, dst = gfx.Item(3), gfx.Item(4)
	m.targets = map[gfx.ID]string{src: toolCommon, dst: toolIDCard}
	m.dropTool(src, dst)
	if m.toolList[0].id != toolCommon || m.toolList[1].id != toolIDCard || m.toolList[2].id != toolBase64 {
		t.Fatalf("order after moving last to top = %v", m.toolList)
	}
	if m.canDropTool(src, src) {
		t.Fatal("same item should not accept drop")
	}
}

func TestToolListOrderPersists(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "toolbox.json")
	m := NewWithPrefs(prefs)
	src, dst := gfx.Item(1), gfx.Item(2)
	m.targets = map[gfx.ID]string{src: toolIDCard, dst: toolBase64}
	m.dropTool(src, dst)
	m.sideSplit.Pos = 300
	m.savePrefs()

	m2 := NewWithPrefs(prefs)
	if len(m2.toolList) != 3 || m2.toolList[0].id != toolIDCard || m2.toolList[1].id != toolBase64 || m2.toolList[2].id != toolCommon {
		t.Fatalf("restored order = %v", m2.toolList)
	}
	if m2.active != toolIDCard {
		t.Fatalf("active = %q, want topmost %q", m2.active, toolIDCard)
	}
	if m2.sideSplit.Pos != 300 {
		t.Fatalf("restored sidebar width = %v", m2.sideSplit.Pos)
	}

	// A saved order with unknown or missing ids falls back safely.
	raw := `{"order":["common","ghost"]}`
	if err := os.WriteFile(prefs, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	m3 := NewWithPrefs(prefs)
	if len(m3.toolList) != 3 || m3.toolList[0].id != toolCommon || m3.toolList[1].id != toolBase64 || m3.toolList[2].id != toolIDCard {
		t.Fatalf("repaired order = %v", m3.toolList)
	}
}

func TestAutoCopyAfterConvertDefaultsOffAndPersists(t *testing.T) {
	prefs := filepath.Join(t.TempDir(), "toolbox.json")
	m := NewWithPrefs(prefs)
	if m.AutoCopyAfterConvert() {
		t.Fatal("auto copy should default to off")
	}
	m.SetAutoCopyAfterConvert(true)
	if !m.AutoCopyAfterConvert() {
		t.Fatal("auto copy did not turn on")
	}
	raw, err := os.ReadFile(prefs)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"autoCopyAfterConvert": true`) {
		t.Fatalf("prefs missing auto copy flag: %s", raw)
	}
	reloaded := NewWithPrefs(prefs)
	if !reloaded.AutoCopyAfterConvert() {
		t.Fatal("auto copy did not reload")
	}
	reloaded.SetAutoCopyAfterConvert(false)
	if reloaded.AutoCopyAfterConvert() {
		t.Fatal("auto copy did not turn off")
	}
}
