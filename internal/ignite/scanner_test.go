package ignite

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFindMavenRootAndModule(t *testing.T) {
	root := t.TempDir()
	agg := filepath.Join(root, "COMM", "demo-base-dic-code")
	srv := filepath.Join(agg, "demo-base-dic-code.server")
	if err := os.MkdirAll(srv, 0o755); err != nil {
		t.Fatal(err)
	}
	aggPom := `<project><artifactId>demo-base-dic-code</artifactId><packaging>pom</packaging>
<modules><module>demo-base-dic-code-starter</module><module>demo-base-dic-code.server</module></modules></project>`
	if err := os.WriteFile(filepath.Join(agg, "pom.xml"), []byte(aggPom), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srv, "pom.xml"), []byte(`<project><parent><artifactId>demo-base-dic-code</artifactId></parent><artifactId>demo-base-dic-code.server</artifactId></project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	gotRoot, rel := findMavenRoot(srv, root)
	if gotRoot != agg || rel != "demo-base-dic-code.server" {
		t.Fatalf("findMavenRoot = %q, %q", gotRoot, rel)
	}
	if dir := findModuleDir(root, "demo-base-dic-code.server"); dir != srv {
		t.Fatalf("findModuleDir = %q, want %q", dir, srv)
	}
}

func TestReadRunConfigs(t *testing.T) {
	dir := t.TempDir()
	ws := `<project><component name="RunManager">
	<configuration name="BootstrapApplication" type="SpringBootApplicationConfigurationType">
		<module name="demo-base-dic-code.server" />
		<option name="SPRING_BOOT_MAIN_CLASS" value="com.demo.base.dic.code.server.BootstrapApplication" />
		<option name="VM_PARAMETERS" value="-Xmx1g" />
	</configuration>
	<configuration name="Other" type="MavenRunConfiguration"><module name="x" /></configuration>
</component></project>`
	path := filepath.Join(dir, "workspace.xml")
	if err := os.WriteFile(path, []byte(ws), 0o644); err != nil {
		t.Fatal(err)
	}
	cfgs := readRunConfigs(path)
	if len(cfgs) != 1 {
		t.Fatalf("got %d configs, want 1", len(cfgs))
	}
	if cfgs[0].option("SPRING_BOOT_MAIN_CLASS") != "com.demo.base.dic.code.server.BootstrapApplication" {
		t.Fatalf("main class wrong: %+v", cfgs[0])
	}
	if cfgs[0].option("VM_PARAMETERS") != "-Xmx1g" {
		t.Fatal("vm parameters wrong")
	}
}

func TestSourcesChanged(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "src", "main", "java")
	if err := os.MkdirAll(src, 0o755); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(src, "A.java")
	if err := os.WriteFile(f, []byte("class A {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := Service{MavenRoot: root}
	if !(&Engine{}).sourcesChanged(svc) {
		t.Fatal("zero LastCompile must need a compile")
	}
	svc.LastCompile = time.Now().Add(time.Minute)
	if (&Engine{}).sourcesChanged(svc) {
		t.Fatal("newer LastCompile should skip compile")
	}
	svc.LastCompile = time.Now().Add(-time.Minute)
	if !(&Engine{}).sourcesChanged(svc) {
		t.Fatal("older LastCompile should trigger compile")
	}
}

func TestSourcesChangedIncludesDeps(t *testing.T) {
	root := t.TempDir()
	svcRoot := filepath.Join(root, "purchase-manage")
	depRoot := filepath.Join(root, "crcc-supplier-purchase-common")
	for _, dir := range []string{svcRoot, depRoot} {
		if err := os.MkdirAll(filepath.Join(dir, "src", "main", "resources"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	svc := Service{MavenRoot: svcRoot, Deps: []string{depRoot}, LastCompile: time.Now().Add(-time.Minute)}
	if (&Engine{}).sourcesChanged(svc) {
		t.Fatal("unchanged dependency module must not trigger a compile")
	}
	mapper := filepath.Join(depRoot, "src", "main", "resources", "OrderMapper.xml")
	if err := os.WriteFile(mapper, []byte("<mapper/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !(&Engine{}).sourcesChanged(svc) {
		t.Fatal("a change under a dependency module must trigger a compile")
	}
	svc.LastCompile = time.Now().Add(time.Minute)
	if (&Engine{}).sourcesChanged(svc) {
		t.Fatal("a fresh compile should cover the dependency module again")
	}
}

func TestBuildEnv(t *testing.T) {
	e := &Engine{}
	svc := Service{JDK: "/Library/Java/JavaVirtualMachines/zulu-11.jdk/Contents/Home", Profile: "uat", Env: "FOO=bar\n# c\nBAZ = qux "}
	env := e.buildEnv(svc)
	has := func(want string) bool {
		for _, kv := range env {
			if kv == want {
				return true
			}
		}
		return false
	}
	if !has("PROFILES_ACTIVE=uat") || !has("FOO=bar") || !has("BAZ=qux") || !has("JAVA_HOME="+svc.JDK) {
		t.Fatalf("env missing entries: %v", env)
	}
}

func TestSplitArgs(t *testing.T) {
	got := splitArgs(`-Xmx1g -Dfoo="a b" '-Dbar=c d'`)
	want := []string{"-Xmx1g", "-Dfoo=a b", "-Dbar=c d"}
	if len(got) != len(want) {
		t.Fatalf("splitArgs = %q", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("splitArgs[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestMissingSymbols(t *testing.T) {
	lines := []string{
		"[ERROR] /x/SubcontractLibEvelDetail.java:[21,52] 找不到符号",
		"[ERROR]   符号:   类 SubcontractorPlatformRestriction",
		"[ERROR]   位置: 类 com.subcontractor.lib.purchase.starter.evel.entity.SubcontractLibEvelDetail",
		"[ERROR] /x/A.java:[10,5] 找不到符号",
		"[ERROR]   符号:   类 SubcontractorSupplierWarn",
		"[ERROR]   位置: 程序包 com.subcontractor.common.entity.apply",
		"[ERROR] /x/B.java:[1,1] cannot find symbol",
		"[ERROR]   symbol:   class MissingThing",
		"[ERROR]   location: package com.example.foo",
	}
	got := missingSymbols(lines)
	if len(got) != 2 {
		t.Fatalf("got %+v, want 2 symbols", got)
	}
	if got[0].Class != "SubcontractorSupplierWarn" || got[0].Package != "com.subcontractor.common.entity.apply" {
		t.Fatalf("first symbol wrong: %+v", got[0])
	}
	if got[1].Class != "MissingThing" || got[1].Package != "com.example.foo" {
		t.Fatalf("second symbol wrong: %+v", got[1])
	}
}

func TestScanProjectsFindsNpm(t *testing.T) {
	root := t.TempDir()
	proj := filepath.Join(root, "demo")
	if err := os.MkdirAll(filepath.Join(proj, ".idea"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(proj, ".idea", "workspace.xml"), []byte(`<project/>`), 0o644); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(proj, "web-ui")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatal(err)
	}
	pkg := `{"scripts":{"dev":"vite","lint":"eslint .","build":"vite build"}}`
	if err := os.WriteFile(filepath.Join(web, "package.json"), []byte(pkg), 0o644); err != nil {
		t.Fatal(err)
	}
	// a package without a dev-like script is not proposed
	lib := filepath.Join(proj, "lib")
	if err := os.MkdirAll(lib, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lib, "package.json"), []byte(`{"scripts":{"build":"tsc"}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	e := &Engine{}
	got := e.ScanProjects(root, map[string]bool{})
	if len(got) != 1 {
		t.Fatalf("got %d candidates, want 1 npm candidate: %+v", len(got), got)
	}
	sc := got[0]
	if sc.Service.Kind != "npm" || sc.Service.NpmScript != "dev" || sc.Service.ModuleDir != web {
		t.Fatalf("npm candidate wrong: %+v", sc)
	}
	if len(sc.Scripts) != 3 {
		t.Fatalf("scripts = %v", sc.Scripts)
	}
	if sc.Service.Group != "demo" {
		t.Fatalf("group = %q", sc.Service.Group)
	}
}

func TestPickNpmScript(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{[]string{"build", "dev", "serve"}, "dev"},
		{[]string{"build", "serve"}, "serve"},
		{[]string{"start"}, "start"},
		{[]string{"build", "dev:h5"}, "dev:h5"},
		{[]string{"build", "lint"}, ""},
	}
	for _, c := range cases {
		if got := pickNpmScript(c.in); got != c.want {
			t.Errorf("pickNpmScript(%v) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestScanProjectsFallbackWithoutIdea(t *testing.T) {
	gw := filepath.Join(t.TempDir(), "crcc-purchase-gateway")
	srcDir := filepath.Join(gw, "src", "main", "java", "com", "crcc", "gateway")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(gw, "pom.xml"), []byte(`<project><artifactId>crcc-purchase-gateway</artifactId></project>`), 0o644); err != nil {
		t.Fatal(err)
	}
	javaSrc := "package com.crcc.gateway;\n\n@SpringBootApplication\npublic class GatewayApplication {\n}\n"
	if err := os.WriteFile(filepath.Join(srcDir, "GatewayApplication.java"), []byte(javaSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	e := &Engine{}
	got := e.ScanProjects(gw, map[string]bool{})
	if len(got) != 1 {
		t.Fatalf("got %d candidates, want 1: %+v", len(got), got)
	}
	svc := got[0].Service
	if svc.MainClass != "com.crcc.gateway.GatewayApplication" {
		t.Fatalf("MainClass = %q", svc.MainClass)
	}
	if svc.ModuleDir != gw || svc.MavenRoot != gw || svc.Name != "crcc-purchase-gateway" {
		t.Fatalf("unexpected service: %+v", svc)
	}
}
