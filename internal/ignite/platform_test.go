package ignite

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func envLookup(values map[string]string) func(string) string {
	return func(key string) string { return values[key] }
}

func envContains(env []string, want string) bool {
	for _, kv := range env {
		if kv == want {
			return true
		}
	}
	return false
}

func envValueCount(env []string, key string) (string, int) {
	value := ""
	count := 0
	for _, kv := range env {
		i := strings.IndexByte(kv, '=')
		if i > 0 && strings.EqualFold(kv[:i], key) {
			value = kv[i+1:]
			count++
		}
	}
	return value, count
}

func TestBuildEnvWindows(t *testing.T) {
	winEnv := []string{`Path=C:\Windows\System32`, `SystemRoot=C:\Windows`, `USERPROFILE=C:\Users\demo`}
	svc := Service{
		JDK:     `C:\Program Files\Java\jdk-17`,
		Profile: "uat",
		Env:     "FOO=bar\r\nBAZ = C:\\a b ",
	}
	env := buildEnvFor("windows", winEnv, svc, "")
	path, count := envValueCount(env, "PATH")
	if count != 1 {
		t.Fatalf("PATH should appear once (case-insensitive), got %d: %v", count, env)
	}
	if !envContains(env, `JAVA_HOME=C:\Program Files\Java\jdk-17`) ||
		!envContains(env, "PROFILES_ACTIVE=uat") ||
		!envContains(env, "FOO=bar") ||
		!envContains(env, "BAZ=C:\\a b") {
		t.Fatalf("missing env entries: %v", env)
	}
	entries := strings.Split(path, ";")
	if len(entries) == 0 || entries[0] != `C:\Program Files\Java\jdk-17\bin` {
		t.Fatalf("PATH entries = %q, want JDK bin first", entries)
	}
	for _, e := range entries {
		if strings.Contains(e, "/opt/homebrew") || strings.Contains(e, "/usr/bin") || strings.Contains(e, "/usr/local/bin") {
			t.Fatalf("Windows PATH must not include Unix dirs: %q", entries)
		}
	}
	if !hasPathDir(path, `C:\Windows\System32`, "windows") || !hasPathDir(path, `C:\Windows`, "windows") {
		t.Fatalf("Windows PATH missing system dirs: %q", path)
	}

	npmEnv := buildEnvFor("windows", winEnv, Service{Kind: "npm"}, `C:\Program Files\nodejs\npm.cmd`)
	npmPath, count := envValueCount(npmEnv, "PATH")
	if count != 1 {
		t.Fatalf("PATH should appear once for npm env, got %d", count)
	}
	if entries := strings.Split(npmPath, ";"); len(entries) == 0 || entries[0] != `C:\Program Files\nodejs` {
		t.Fatalf("npm PATH entries = %q, want npm dir first", entries)
	}
}

func TestBuildEnvUnix(t *testing.T) {
	env := buildEnvFor("darwin", []string{"PATH=/usr/bin:/bin", "HOME=/Users/demo"}, Service{JDK: "/opt/jdk", Profile: "dev"}, "")
	path, count := envValueCount(env, "PATH")
	if count != 1 {
		t.Fatalf("PATH count = %d", count)
	}
	if strings.Contains(path, ";") {
		t.Fatalf("Unix PATH must use colons: %q", path)
	}
	entries := strings.Split(path, ":")
	if entries[0] != "/opt/jdk/bin" {
		t.Fatalf("entries = %q, want JDK bin first", entries)
	}
	if !hasPathDir(path, "/opt/homebrew/bin", "darwin") || !hasPathDir(path, "/usr/local/bin", "darwin") {
		t.Fatalf("darwin PATH missing Homebrew dirs: %q", path)
	}
	unixCount := 0
	for _, e := range entries {
		if e == "/usr/bin" {
			unixCount++
		}
	}
	if unixCount != 1 {
		t.Fatalf("/usr/bin should appear once: %q", entries)
	}
	if !envContains(env, "JAVA_HOME=/opt/jdk") || !envContains(env, "PROFILES_ACTIVE=dev") {
		t.Fatalf("missing env entries: %v", env)
	}
	linuxEnv := buildEnvFor("linux", []string{"PATH=/usr/bin"}, Service{}, "")
	linuxPath, _ := envValueCount(linuxEnv, "PATH")
	if hasPathDir(linuxPath, "/opt/homebrew/bin", "linux") {
		t.Fatalf("linux must not get Homebrew path: %q", linuxPath)
	}
}

func TestJavaExecutableFor(t *testing.T) {
	if got := javaExecutableFor("windows", `C:\jdk`); got != `C:\jdk\bin\java.exe` {
		t.Fatalf("windows java = %q", got)
	}
	if got := javaExecutableFor("windows", ""); got != "java.exe" {
		t.Fatalf("windows default java = %q", got)
	}
	if got := javaExecutableFor("darwin", "/jdk"); got != "/jdk/bin/java" {
		t.Fatalf("darwin java = %q", got)
	}
}

func TestDiscoverJDKsInLayouts(t *testing.T) {
	macRoot := t.TempDir()
	macHome := filepath.Join(macRoot, "zulu-17.jdk", "Contents", "Home")
	writeFile(t, filepath.Join(macHome, "bin", "java"), "")
	macJDKs := discoverJDKsIn("darwin", []string{macRoot, filepath.Join(macRoot, "missing")}, "")
	if len(macJDKs) != 1 || macJDKs[0].Name != "zulu-17" || macJDKs[0].Home != macHome {
		t.Fatalf("mac JDKs = %+v", macJDKs)
	}

	winRoot := t.TempDir()
	winHome := filepath.Join(winRoot, "jdk-17.0.9")
	writeFile(t, filepath.Join(winHome, "bin", "java.exe"), "")
	extraHome := filepath.Join(t.TempDir(), "custom-jdk")
	writeFile(t, filepath.Join(extraHome, "bin", "java.exe"), "")
	winJDKs := discoverJDKsIn("windows", []string{winRoot}, extraHome)
	if len(winJDKs) != 2 {
		t.Fatalf("windows JDKs = %+v", winJDKs)
	}
	got := map[string]string{}
	for _, j := range winJDKs {
		got[j.Name] = j.Home
	}
	if got["jdk-17.0.9"] != winHome || got["custom-jdk"] != extraHome {
		t.Fatalf("windows JDK names/homes = %+v", got)
	}
}

func TestJdkRootsFor(t *testing.T) {
	roots := jdkRootsFor("windows", envLookup(map[string]string{
		"ProgramFiles":      `C:\PF`,
		"ProgramFiles(x86)": `C:\PF86`,
		"LocalAppData":      `C:\LA`,
	}), `C:\Users\demo`)
	joined := strings.Join(roots, "|")
	for _, want := range []string{
		filepath.Join(`C:\PF`, "Java"),
		filepath.Join(`C:\PF`, "Eclipse Adoptium"),
		filepath.Join(`C:\PF86`, "Amazon Corretto"),
		filepath.Join(`C:\LA`, "Programs", "Eclipse Adoptium"),
		filepath.Join(`C:\Users\demo`, ".jdks"),
	} {
		if !strings.Contains(joined, want) {
			t.Fatalf("windows JDK roots missing %q: %v", want, roots)
		}
	}
	empty := jdkRootsFor("windows", envLookup(map[string]string{}), "")
	if len(empty) != 0 {
		t.Fatalf("empty windows env should produce no roots, got %v", empty)
	}
	linuxRoots := jdkRootsFor("linux", envLookup(nil), "/home/demo")
	if len(linuxRoots) == 0 || linuxRoots[0] != "/usr/lib/jvm" {
		t.Fatalf("linux JDK roots = %v", linuxRoots)
	}
}

func TestResolveJDKNameVersions(t *testing.T) {
	jdks := []JDK{
		{Name: "jdk-17.0.9", Home: `C:\jdk17`},
		{Name: "jdk1.8.0_392", Home: `C:\jdk8`},
		{Name: "zulu-11", Home: `C:\zulu11`},
		{Name: "jdk-21.0.1", Home: `C:\jdk21`},
	}
	cases := map[string]string{
		"jdk-17.0.9":  `C:\jdk17`,
		"17":          `C:\jdk17`,
		"corretto-17": `C:\jdk17`,
		"8":           `C:\jdk8`,
		"1.8":         `C:\jdk8`,
		"zulu-11":     `C:\zulu11`,
		"21":          `C:\jdk21`,
		"missing":     "",
	}
	for name, want := range cases {
		if got := resolveJDKName(name, jdks); got != want {
			t.Errorf("resolveJDKName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestDiscoverNpmsWindows(t *testing.T) {
	root := t.TempDir()
	pfNode := filepath.Join(root, "Program Files", "nodejs", "npm.cmd")
	volta := filepath.Join(root, "LocalAppData", "Volta", "bin", "npm.exe")
	nvm20 := filepath.Join(root, "nvm", "v20.11.0", "npm.cmd")
	nvm18 := filepath.Join(root, "nvm", "v18.19.0", "npm.cmd")
	global := filepath.Join(root, "AppData", "npm", "npm.cmd")
	symlink := filepath.Join(root, "nvm-current", "npm.cmd")
	for _, p := range []string{pfNode, volta, nvm20, nvm18, global, symlink} {
		writeFile(t, p, "")
	}
	getenv := envLookup(map[string]string{
		"ProgramFiles":      filepath.Join(root, "Program Files"),
		"ProgramFiles(x86)": "",
		"LocalAppData":      filepath.Join(root, "LocalAppData"),
		"NVM_HOME":          filepath.Join(root, "nvm"),
		"NVM_SYMLINK":       filepath.Join(root, "nvm-current"),
		"APPDATA":           filepath.Join(root, "AppData"),
	})
	noLookPath := func(string) (string, error) { return "", errors.New("not on PATH") }
	opts := discoverNpmsFor("windows", getenv, filepath.Join(root, "home"), fileExists, noLookPath)
	labels := map[string]string{}
	index := map[string]int{}
	for i, o := range opts {
		labels[o.Path] = o.Label
		index[o.Path] = i
	}
	for _, want := range []string{pfNode, volta, nvm20, nvm18, global, symlink} {
		if _, ok := labels[want]; !ok {
			t.Fatalf("discoverNpmsFor missing %q: %+v", want, opts)
		}
	}
	if labels[symlink] != "nvm-windows" {
		t.Fatalf("symlink label = %q", labels[symlink])
	}
	if labels[nvm20] != "v20.11.0 (nvm)" || labels[nvm18] != "v18.19.0 (nvm)" {
		t.Fatalf("nvm labels = %q, %q", labels[nvm20], labels[nvm18])
	}
	if index[nvm20] > index[nvm18] {
		t.Fatalf("newer nvm version should come first: %+v", opts)
	}
	if got := npmPathResolve("windows", getenv, "", fileExists, noLookPath); got != symlink {
		t.Fatalf("npmPathResolve = %q, want NVM_SYMLINK %q", got, symlink)
	}
	fallback := npmPathResolve("windows", envLookup(nil), "", func(string) bool { return false }, func(string) (string, error) {
		return `C:\fallback\npm.cmd`, nil
	})
	if fallback != `C:\fallback\npm.cmd` {
		t.Fatalf("npm fallback = %q", fallback)
	}
}

func TestMvnCandidatesAndResolve(t *testing.T) {
	darwin := mvnCandidates("darwin", envLookup(nil), "")
	if len(darwin) == 0 || darwin[0] != "/opt/homebrew/bin/mvn" {
		t.Fatalf("darwin mvn candidates = %v", darwin)
	}
	win := mvnCandidates("windows", envLookup(map[string]string{
		"MAVEN_HOME":   `C:\maven`,
		"ProgramFiles": `C:\PF`,
		"ProgramData":  `C:\PD`,
	}), `C:\Users\demo`)
	joined := strings.Join(win, "|")
	if !strings.HasSuffix(win[0], "mvn.cmd") || !strings.Contains(joined, "mvn.cmd") || !strings.Contains(joined, "mvn.bat") {
		t.Fatalf("windows mvn candidates = %v", win)
	}
	if !strings.Contains(joined, filepath.Join(`C:\maven`, "bin", "mvn.cmd")) {
		t.Fatalf("MAVEN_HOME candidate missing: %v", win)
	}
	truth := filepath.Join(`C:\tools`, "apache-maven-3.9.6", "bin", "mvn.cmd")
	got := mvnPathResolve("windows", envLookup(map[string]string{"ProgramFiles": `C:\tools`}), "",
		func(p string) bool { return p == truth },
		func(pattern string) []string {
			if strings.Contains(pattern, "apache-maven") {
				return []string{truth}
			}
			return nil
		},
		func(string) (string, error) { return "", errors.New("no mvn") })
	if got != truth {
		t.Fatalf("mvnPathResolve glob = %q, want %q", got, truth)
	}
	got = mvnPathResolve("windows", envLookup(nil), "", func(string) bool { return false }, func(string) []string { return nil },
		func(string) (string, error) { return `/custom/mvn`, nil })
	if got != "/custom/mvn" {
		t.Fatalf("mvnPathResolve fallback = %q", got)
	}
}

func TestWindowsBatchCommandLine(t *testing.T) {
	if !isWindowsBatch(`C:\Program Files\nodejs\npm.cmd`) || !isWindowsBatch("/usr/bin/mvn.BAT") {
		t.Fatal("batch scripts should be recognized")
	}
	if isWindowsBatch(`C:\Program Files\nodejs\npm.exe`) || isWindowsBatch("/usr/bin/npm") {
		t.Fatal("executables are not batch scripts")
	}
	line := windowsBatchCommandLine(`C:\Windows\System32\cmd.exe`, `C:\Program Files\nodejs\npm.cmd`, []string{"run", "dev"})
	want := `C:\Windows\System32\cmd.exe /d /s /c ""C:\Program Files\nodejs\npm.cmd" run dev"`
	if line != want {
		t.Fatalf("batch command line = %q, want %q", line, want)
	}
	if got := quoteCmdToken(""); got != `""` {
		t.Fatalf("empty quote = %q", got)
	}
}

func TestStartCommandTextWindows(t *testing.T) {
	e := &Engine{rt: map[string]*Runtime{}}
	npmFile := filepath.Join(t.TempDir(), "npm.cmd")
	writeFile(t, npmFile, "")
	npmText := e.startCommandTextFor("windows", Service{
		Kind:      "npm",
		ModuleDir: `C:\web app`,
		NpmScript: "dev",
		NpmBin:    npmFile,
	})
	if !strings.Contains(npmText, `cd /d "C:\web app"`) || !strings.Contains(npmText, "run dev") || !strings.Contains(npmText, npmFile) {
		t.Fatalf("windows npm command text = %q", npmText)
	}
	javaText := e.startCommandTextFor("windows", Service{
		ModuleDir: `C:\proj\app`,
		MainClass: "a.Main",
		Profile:   "uat",
		JDK:       `C:\Program Files\Java\jdk-17`,
		VMOptions: "-Xmx1g",
	})
	for _, want := range []string{
		`cd /d C:\proj\app`,
		`set "PROFILES_ACTIVE=uat"`,
		`set "JAVA_HOME=C:\Program Files\Java\jdk-17"`,
		`"C:\Program Files\Java\jdk-17\bin\java.exe"`,
		"-cp",
		"a.Main",
	} {
		if !strings.Contains(javaText, want) {
			t.Fatalf("windows java command text missing %q: %q", want, javaText)
		}
	}
}

func fakeIDEAExecutable(t *testing.T) string {
	t.Helper()
	switch runtime.GOOS {
	case "darwin":
		dir := filepath.Join(t.TempDir(), "IntelliJ IDEA.app")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		return dir
	case "windows":
		p := filepath.Join(t.TempDir(), "idea64.exe")
		if err := os.WriteFile(p, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	default:
		p := filepath.Join(t.TempDir(), "idea.sh")
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
}

func TestFindIDEAFromPatterns(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "IntelliJ IDEA 2024.1.app")
	if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	if got := findIDEAFrom([]string{filepath.Join(root, "IntelliJ IDEA*.app")}); got != app {
		t.Fatalf("findIDEAFrom = %q, want %q", got, app)
	}
	if got := findIDEAFrom([]string{filepath.Join(root, "missing*.app"), ""}); got != "" {
		t.Fatalf("missing glob should return empty, got %q", got)
	}
}

func TestOpenURLThroughViva(t *testing.T) {
	m, _ := setupModel(t)
	m.eng.Runtime("svc-aaa").setPorts([]int{8080})
	driver := open(t, m)
	click(t, driver, "打开端口 8080")
	waitFor(t, driver, func() bool {
		u, ok := driver.LastOpenedURL()
		return ok && u == "http://localhost:8080"
	})
}

func TestOpenPathThroughViva(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	dir := t.TempDir()
	<-openPath(dir)
	if p, ok := driver.LastRevealedPath(); !ok || p != dir {
		t.Fatalf("LastRevealedPath = %q, %t, want %q", p, ok, dir)
	}
	file := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	<-openPath(file)
	if p, ok := driver.LastOpenedPath(); !ok || p != file {
		t.Fatalf("LastOpenedPath = %q, %t, want %q", p, ok, file)
	}
}

func TestOpenInIDEAThroughViva(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	projectDir := t.TempDir()
	exe := fakeIDEAExecutable(t)
	old := findIDEA
	findIDEA = func() string { return exe }
	t.Cleanup(func() { findIDEA = old })
	<-openInIDEA(projectDir)
	if gotExe, gotPath, ok := driver.LastOpenedWith(); !ok || gotExe != exe || gotPath != projectDir {
		t.Fatalf("LastOpenedWith = %q, %q, %t, want %q, %q", gotExe, gotPath, ok, exe, projectDir)
	}
}

func TestNotificationThroughViva(t *testing.T) {
	m, _ := setupModel(t)
	driver := open(t, m)
	m.eng.notify = defaultNotify
	m.eng.sendNotify("编译失败", "订单服务")
	waitFor(t, driver, func() bool { return len(driver.Notifications()) == 1 })
	got := driver.Notifications()[0]
	if got.Title != "编译失败" || got.Body != "订单服务" {
		t.Fatalf("notification = %+v", got)
	}
}
