package toolbox

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/desktop"
)

func writeFileForTest(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func bastionFixture(t *testing.T, now time.Time) bastionPaths {
	t.Helper()
	base := t.TempDir()
	p := bastionPaths{
		sessionsDir: filepath.Join(base, "bastion/sessions"),
		tnsFile:     filepath.Join(base, "bastion/tnsnames.ora"),
		clientFile:  filepath.Join(base, "bastion/client"),
		opsConfig:   filepath.Join(base, "ops/store-conf.json"),
		dbeaverJSON: filepath.Join(base, "dbeaver/data-sources-tns-127.0.0.1.json"),
		shimLog:     filepath.Join(base, "logs/bastion-shim.log"),
		shimScript:  filepath.Join(base, "bin/bastion-shim"),
		dbeaverBin:  filepath.Join(base, "DBeaver.app/Contents/MacOS/dbeaver"),
		dbeaverOrig: filepath.Join(base, "DBeaver.app/Contents/MacOS/dbeaver.orig"),
		dbxApp:      filepath.Join(base, "DBX.app"),
		datagripApp: filepath.Join(base, "DataGrip.app"),
		dbeaverApp:  filepath.Join(base, "DBeaver.app"),
	}
	writeFileForTest(t, filepath.Join(p.sessionsDir, "CRCC_A"), "51755 100\n")
	writeFileForTest(t, filepath.Join(p.sessionsDir, "CRCC_B"), "51756 200\n")
	writeFileForTest(t, filepath.Join(p.sessionsDir, "CRCC_C"), "51757 300\n")
	writeFileForTest(t, filepath.Join(p.sessionsDir, "BAD"), "oops\n")
	writeFileForTest(t, p.tnsFile, strings.Join([]string{
		"CRCC_A=(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT=51755))(CONNECT_DATA=(SERVICE_NAME=svc_a)))",
		"CRCC_B=(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT=9999))(CONNECT_DATA=(SERVICE_NAME=svc_b)))",
		"CRCC_OLD=(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT=51758))(CONNECT_DATA=(SERVICE_NAME=svc_old)))",
	}, "\n")+"\n")
	writeFileForTest(t, p.clientFile, "datagrip\n")
	writeFileForTest(t, p.opsConfig, `{"language":"ZH_CN","loginAccounts":"[{\"username\":\"pangtao\",\"host\":\"10.203.4.6\",\"port\":\"443\"}]"}`)
	writeFileForTest(t, p.dbeaverJSON, `{"connections":{"oracle_thin-x":{"provider":"oracle","configuration":{"user":"CRCC_A","port":"51755","database":"svc_a"}}}}`)
	if err := os.Chtimes(p.dbeaverJSON, now.Add(-5*time.Second), now.Add(-5*time.Second)); err != nil {
		t.Fatal(err)
	}
	writeFileForTest(t, p.shimLog, strings.Join([]string{
		"[2026-12-30 11:21:31] ==== shim start: args=[] ppid=1 ====",
		"[2026-12-30 11:21:31] client=datagrip (from file)",
		"[2026-12-30 11:21:31] open DataGrip",
		"[2026-12-30 13:34:12] ==== shim start: args=[] ppid=2 ====",
		"[2026-12-30 13:34:12] client=dbx (from file)",
		"[2026-12-30 13:34:13] open DBX",
	}, "\n")+"\n")
	writeFileForTest(t, p.shimScript, "#!/bin/bash\n")
	writeFileForTest(t, p.dbeaverBin, "#!/bin/bash\n# DBeaver launcher intercepted by bastion-shim.\nexec /x/bin/bastion-shim \"$@\"\n")
	writeFileForTest(t, p.dbeaverOrig, "binary")
	for _, dir := range []string{p.dbxApp, p.datagripApp, p.dbeaverApp} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	return p
}

func fixtureProbe(now time.Time) bastionProbe {
	return bastionProbe{
		Now: func() time.Time { return now },
		Processes: func() []bastionProcess {
			return []bastionProcess{
				{PID: 100, Comm: "./usmsso"},
				{PID: 200, Comm: "./usmsso"},
				{PID: 300, Comm: "/bin/zsh"},
				{PID: 999, Comm: "/usr/sbin/something"},
				{PID: 34581, Comm: "/Applications/OperationsClient.app/Contents/MacOS/OperationsClient"},
				{PID: 34724, Comm: "/Applications/OperationsClient.app/Contents/Resources/app.asar.unpacked/.webpack/deps/gmtun/darwin/gmcli"},
				{PID: 21576, Comm: "/Applications/DBX.app/Contents/MacOS/dbx"},
			}
		},
		Listeners: func() map[int]int {
			return map[int]int{51755: 100, 51756: 999}
		},
	}
}

func TestParseTNSEntries(t *testing.T) {
	entries := parseTNSEntries(strings.Join([]string{
		"B_ALIAS=(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT=2))(CONNECT_DATA=(SERVICE_NAME=bbb)))",
		"# comment line",
		"A_ALIAS = (DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT=1))(CONNECT_DATA=(SERVICE_NAME=aaa)))",
		"A_ALIAS=(DESCRIPTION=(ADDRESS=(PROTOCOL=TCP)(HOST=127.0.0.1)(PORT=3)))",
	}, "\n"))
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	if entries[0].Alias != "A_ALIAS" || entries[0].Port != 1 || entries[0].Service != "aaa" {
		t.Fatalf("first entry = %+v", entries[0])
	}
	if entries[1].Alias != "B_ALIAS" || entries[1].Port != 2 || entries[1].Service != "bbb" {
		t.Fatalf("second entry = %+v", entries[1])
	}
}

func TestParseClientConfig(t *testing.T) {
	cases := []struct {
		raw, exists string
		value       string
		invalid     bool
	}{
		{"datagrip\n", "1", clientDataGrip, false},
		{"DBX\n", "1", clientDBX, false},
		{"  \n", "1", clientDBX, false},
		{"", "0", clientDBX, false},
		{"someting-else\n", "1", clientDBX, true},
	}
	for _, c := range cases {
		cfg := parseClientConfig(c.raw, c.exists == "1")
		if cfg.Value != c.value || cfg.Invalid != c.invalid {
			t.Fatalf("parseClientConfig(%q, %s) = %+v", c.raw, c.exists, cfg)
		}
	}
}

func TestCollectBastion(t *testing.T) {
	now := time.Date(2026, 12, 30, 13, 40, 0, 0, time.Local)
	p := bastionFixture(t, now)
	st := collectBastion(p, fixtureProbe(now))

	if !st.Ops.Running || !st.Ops.GMCliRunning {
		t.Fatalf("ops running = %+v", st.Ops)
	}
	if len(st.Ops.Accounts) != 1 || st.Ops.Accounts[0].Username != "pangtao" || st.Ops.Accounts[0].Host != "10.203.4.6" {
		t.Fatalf("ops accounts = %+v", st.Ops.Accounts)
	}
	if st.Client.Value != clientDataGrip || st.Client.Source != "文件" || !st.Client.FileExists {
		t.Fatalf("client = %+v", st.Client)
	}
	if !st.Shim.StubInstalled || !st.Shim.OrigPresent || !st.Shim.ScriptPresent {
		t.Fatalf("shim = %+v", st.Shim)
	}
	if !st.Shim.DBXInstalled || !st.Shim.DataGripInstalled || !st.Shim.DBeaverInstalled {
		t.Fatalf("apps = %+v", st.Shim)
	}
	if len(st.Shim.Running) != 1 || st.Shim.Running[0] != clientLabelDBX {
		t.Fatalf("running clients = %v", st.Shim.Running)
	}
	if len(st.Shim.LastDecision) == 0 || !strings.Contains(strings.Join(st.Shim.LastDecision, "\n"), "client=dbx") {
		t.Fatalf("last decision = %v", st.Shim.LastDecision)
	}
	if strings.Contains(strings.Join(st.Shim.LastDecision, "\n"), "open DataGrip") {
		t.Fatalf("last decision included the previous block: %v", st.Shim.LastDecision)
	}

	if len(st.Sessions) != 4 {
		t.Fatalf("sessions = %+v", st.Sessions)
	}
	byAccount := map[string]bastionSession{}
	for _, s := range st.Sessions {
		byAccount[s.Account] = s
	}
	a := byAccount["CRCC_A"]
	if !a.Healthy() || !a.PIDAlive || !a.IsUSMSSo || !a.Listening || !a.TNSMatched {
		t.Fatalf("CRCC_A = %+v issues=%v", a, a.Issues())
	}
	b := byAccount["CRCC_B"]
	if b.Healthy() {
		t.Fatalf("CRCC_B should be unhealthy: %+v", b)
	}
	bIssues := strings.Join(b.Issues(), "|")
	if !strings.Contains(bIssues, "被其他进程占用") || !strings.Contains(bIssues, "端口不一致") {
		t.Fatalf("CRCC_B issues = %v", b.Issues())
	}
	c := byAccount["CRCC_C"]
	if c.Healthy() || c.IsUSMSSo || c.Listening || c.TNSAlias {
		t.Fatalf("CRCC_C = %+v", c)
	}
	cIssues := strings.Join(c.Issues(), "|")
	if !strings.Contains(cIssues, "不是 usmsso") || !strings.Contains(cIssues, "未监听") || !strings.Contains(cIssues, "缺少该账号") {
		t.Fatalf("CRCC_C issues = %v", c.Issues())
	}
	if bad := byAccount["BAD"]; !bad.Malformed || bad.Healthy() {
		t.Fatalf("BAD = %+v", bad)
	}

	if len(st.TNS) != 3 {
		t.Fatalf("tns = %+v", st.TNS)
	}
	for _, e := range st.TNS {
		switch e.Alias {
		case "CRCC_A":
			if !e.Live || e.Listener != 100 {
				t.Fatalf("CRCC_A tns = %+v", e)
			}
		case "CRCC_B":
			if e.Live {
				t.Fatalf("CRCC_B tns should not be live: %+v", e)
			}
		}
	}

	inj := st.Injected
	if !inj.Present || inj.User != "CRCC_A" || inj.Port != 51755 || inj.Service != "svc_a" || !inj.Fresh {
		t.Fatalf("injected = %+v", inj)
	}
	if inj.Age != 5*time.Second {
		t.Fatalf("injected age = %v", inj.Age)
	}

	// Old injection is marked stale.
	now2 := now.Add(60 * time.Second)
	st2 := collectBastion(p, fixtureProbe(now2))
	if st2.Injected.Fresh {
		t.Fatalf("injected should be stale: %+v", st2.Injected)
	}
}

func TestParseInjectedMissing(t *testing.T) {
	if inj := parseInjected([]byte(`{"connections":{}}`), time.Now(), time.Now()); inj.Present {
		t.Fatalf("empty connections should not be present: %+v", inj)
	}
}

func TestIsShimStub(t *testing.T) {
	dir := t.TempDir()
	stub := filepath.Join(dir, "dbeaver")
	writeFileForTest(t, stub, "#!/bin/bash\nexec /Users/x/bin/bastion-shim \"$@\"\n")
	if !isShimStub(stub) {
		t.Fatal("stub script not recognized")
	}
	orig := filepath.Join(dir, "dbeaver.orig")
	if err := os.WriteFile(orig, make([]byte, 5000), 0o600); err != nil {
		t.Fatal(err)
	}
	if isShimStub(orig) {
		t.Fatal("large binary should not be a shim stub")
	}
	if isShimStub(filepath.Join(dir, "missing")) {
		t.Fatal("missing file should not be a shim stub")
	}
}

func TestBastionClientSwitchWritesAndRefreshes(t *testing.T) {
	now := time.Date(2026, 12, 30, 13, 40, 0, 0, time.Local)
	p := bastionFixture(t, now)
	if err := os.Remove(p.clientFile); err != nil {
		t.Fatal(err)
	}
	m := New()
	m.bastionPaths = &p
	m.bastionProbe = fixtureProbe(now)
	m.refreshBastion()
	if m.bastionClient != clientLabelDBX || m.bastion.Client.FileExists {
		t.Fatalf("default client = %q cfg=%+v", m.bastionClient, m.bastion.Client)
	}
	m.setBastionClient(clientLabelDataGrip)
	raw, err := os.ReadFile(p.clientFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "datagrip\n" {
		t.Fatalf("client file = %q", raw)
	}
	if m.bastionClient != clientLabelDataGrip || m.bastion.Client.Value != clientDataGrip {
		t.Fatalf("after switch: label=%q cfg=%+v", m.bastionClient, m.bastion.Client)
	}
	m.setBastionClient(clientLabelDBX)
	raw, _ = os.ReadFile(p.clientFile)
	if string(raw) != "dbx\n" || m.bastion.Client.Value != clientDBX {
		t.Fatalf("after switching back: file=%q cfg=%+v", raw, m.bastion.Client)
	}
}

func TestBastionViewShowsStatusAndSwitchesClient(t *testing.T) {
	now := time.Date(2026, 12, 30, 13, 40, 0, 0, time.Local)
	p := bastionFixture(t, now)
	writeFileForTest(t, p.clientFile, "dbx\n")
	m := New()
	m.bastionPaths = &p
	m.bastionProbe = fixtureProbe(now)
	m.active = toolBastion
	m.refreshBastion()

	page := ui.NewPage(ui.PageConfig{View: func() { m.View() }})
	driver, err := app.NewDriver(desktop.Configure(page, app.Config{Width: 1200, Height: 900}), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer driver.Close()
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	snap := driver.Snapshot()
	var texts []string
	for _, txt := range snap.Texts {
		texts = append(texts, txt.Value)
	}
	for _, hit := range snap.Hits {
		if hit.Label != "" {
			texts = append(texts, hit.Label)
		}
	}
	joined := strings.Join(texts, "\n")
	for _, want := range []string{"堡垒机连接状态", "CRCC_A", "CRCC_B", "OperationsClient", "刷新"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("page is missing %q; hits:\n%s", want, joined)
		}
	}
	var hitX, hitY float32
	found := false
	for _, hit := range snap.Hits {
		if hit.Label == clientLabelDataGrip && !hit.IsLabel {
			hitX = hit.Bounds.X + hit.Bounds.Width/2
			hitY = hit.Bounds.Y + hit.Bounds.Height/2
			found = true
		}
	}
	if !found {
		t.Fatalf("DataGrip choice not found in hits:\n%s", joined)
	}
	if err := driver.Click(hitX, hitY); err != nil {
		t.Fatal(err)
	}
	if err := driver.Paint(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p.clientFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "datagrip\n" || m.bastionClient != clientLabelDataGrip {
		t.Fatalf("clicking DataGrip did not switch: file=%q label=%q", raw, m.bastionClient)
	}
}
