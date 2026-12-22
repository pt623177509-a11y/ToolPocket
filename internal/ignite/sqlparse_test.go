package ignite

import (
	"strings"
	"testing"
)

func TestSubstituteSQL(t *testing.T) {
	raw := "SELECT * FROM T_USER WHERE ID = ? AND NAME = ? AND DEL_FLAG = ? AND CREATE_TIME > ? AND MEMO = ?"
	params := `123(Long), 张三(String), null, 2026-01-02 03:04:05.0(Timestamp), a,b(String)`
	got := substituteSQL(raw, params)
	want := "SELECT * FROM T_USER WHERE ID = 123 AND NAME = '张三' AND DEL_FLAG = NULL AND CREATE_TIME > '2026-01-02 03:04:05.0' AND MEMO = 'a,b'"
	if got != want {
		t.Fatalf("substituteSQL =\n%q\nwant\n%q", got, want)
	}
	// quote escaping
	if got := substituteSQL("UPDATE t SET name = ?", "O'Brien(String)"); got != "UPDATE t SET name = 'O''Brien'" {
		t.Fatalf("quote escaping wrong: %q", got)
	}
	// fewer params than placeholders leaves the rest untouched
	if got := substituteSQL("SELECT ? , ?", "1(Integer)"); got != "SELECT 1 , ?" {
		t.Fatalf("partial substitution = %q", got)
	}
	// placeholders inside string literals are not substituted
	if got := substituteSQL("SELECT '?' AS q, ? FROM t", "5(Integer)"); got != "SELECT '?' AS q, 5 FROM t" {
		t.Fatalf("literal ? replaced: %q", got)
	}
}

func TestRuntimeCapturesMyBatisSQL(t *testing.T) {
	rt := newRuntime()
	rt.append(`2026-12-18 10:00:00.123 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.selectById - ==>  Preparing: SELECT * FROM T_USER WHERE ID = ? AND NAME = ?`)
	rt.append(`2026-12-18 10:00:00.124 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.selectById - ==> Parameters: 123(Long), 张三(String)`)
	rt.append(`2026-12-18 10:00:00.125 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.selectById - <==      Total: 1`)
	rt.append(`2026-12-18 10:00:01.000 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.update - ==>  Preparing: UPDATE T_USER SET NAME = ? WHERE ID = ?`)
	rt.append(`2026-12-18 10:00:01.001 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.update - ==> Parameters: 李四(String), 456(Long)`)
	rt.append(`2026-12-18 10:00:01.002 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.update - <==    Updates: 1`)
	sqls := rt.SQLs()
	if len(sqls) != 2 {
		t.Fatalf("captured %d statements, want 2: %+v", len(sqls), sqls)
	}
	if sqls[0].SQL != "SELECT * FROM T_USER WHERE ID = 123 AND NAME = '张三'" {
		t.Fatalf("first SQL = %q", sqls[0].SQL)
	}
	if sqls[0].Total != 1 {
		t.Fatalf("first total = %d, want 1", sqls[0].Total)
	}
	if sqls[0].Method != "selectById" {
		t.Fatalf("first method = %q, want selectById", sqls[0].Method)
	}
	if sqls[1].Method != "update" {
		t.Fatalf("second method = %q, want update", sqls[1].Method)
	}
	if sqls[1].SQL != "UPDATE T_USER SET NAME = '李四' WHERE ID = 456" {
		t.Fatalf("second SQL = %q", sqls[1].SQL)
	}
	if sqls[1].Total != -1 {
		t.Fatalf("second total = %d, want -1", sqls[1].Total)
	}
	if rt.SQLRevision() == 0 {
		t.Fatal("SQL revision should advance")
	}
}

func TestRuntimeFlushesPendingSQL(t *testing.T) {
	rt := newRuntime()
	rt.append(`DEBUG x - ==>  Preparing: DELETE FROM T_TMP WHERE ID = ?`)
	if len(rt.SQLs()) != 0 {
		t.Fatalf("statement should be pending until Parameters or flush")
	}
	rt.flushPendingSQL()
	sqls := rt.SQLs()
	if len(sqls) != 1 || !strings.Contains(sqls[0].SQL, "DELETE FROM T_TMP") {
		t.Fatalf("pending SQL not flushed: %+v", sqls)
	}
}

func TestSQLTabShowsStatements(t *testing.T) {
	m, _ := setupModel(t)
	rt := m.eng.Runtime("svc-aaa")
	rt.append(`DEBUG [main] com.demo.OrderMapper.selectById - ==>  Preparing: SELECT * FROM T_ORDER WHERE ID = ?`)
	rt.append(`DEBUG x - ==> Parameters: 42(Long)`)
	rt.append(`DEBUG x - <==      Total: 1`)
	driver := open(t, m)
	if !hasHit(driver, "SQL") {
		t.Fatal("SQL tab should exist for a Java service")
	}
	click(t, driver, "SQL")
	if m.detailTab != "SQL" {
		t.Fatalf("tab not switched: %q", m.detailTab)
	}
	if !shows(driver, "订单服务.selectById:") || !shows(driver, "SELECT * FROM T_ORDER") {
		t.Fatal("SQL view should show the service name, method name and substituted statement")
	}
	if !hasHit(driver, "复制全部 SQL") {
		t.Fatal("copy-all button should be shown in the SQL tab")
	}
	if !shows(driver, "rows: 1") {
		t.Fatal("SQL view should show the row count")
	}
	click(t, driver, "日志")
	if m.detailTab != "日志" {
		t.Fatalf("tab did not switch back: %q", m.detailTab)
	}
}

func TestExtractMyBatisMethod(t *testing.T) {
	cases := map[string]string{
		`2026-12-18 10:00:00.123 DEBUG [http-nio-8080-exec-1] c.c.UserMapper.selectById - ==>  Preparing: SELECT 1`: "selectById",
		`2026-12-18 10:00:00.123 INFO  [main] com.demo.mapper.OrderMapper.listByPage - ==>  Preparing: SELECT 1`:    "listByPage",
		`DEBUG - ==>  Preparing: SELECT 1`:         "",
		`==>  Preparing: INSERT INTO t VALUES (?)`: "",
	}
	for line, want := range cases {
		if got := extractMyBatisMethod(line); got != want {
			t.Errorf("extractMyBatisMethod(%q) = %q, want %q", line, got, want)
		}
	}
}
