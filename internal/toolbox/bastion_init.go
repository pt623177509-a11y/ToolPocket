package toolbox

import (
	"embed"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The bastion shim scripts live in the repository and are installed by the
// toolbox's 初始化 action. The shell script carries a {{HOME}} placeholder so
// the repository never holds a user-specific path; it is filled with the
// current home directory at install time.
//
//go:embed bastionshim/bastion-shim bastionshim/bastion2datagrip bastionshim/bastion2dbx
var bastionShimFS embed.FS

const (
	bastionShimName     = "bastion-shim"
	bastionDataGripName = "bastion2datagrip"
	bastionDBXName      = "bastion2dbx"
)

// bastionInitReport is what one 初始化 run changed, step by step.
type bastionInitReport struct {
	Steps    []string
	Backuped bool
}

// installBastionShim turns an ordinary DBeaver into the bastion-intercepted
// one: it installs the three helper scripts into the bin directory beside
// paths.shimScript, creates ~/.bastion_tns, and swaps DBeaver's launcher for
// the stub that hands off to bastion-shim (the original binary is kept as
// dbeaver.orig). Running it again is safe: unchanged files are left alone and
// a differing file is backed up beside itself first.
func installBastionShim(paths bastionPaths) (bastionInitReport, error) {
	var rep bastionInitReport
	home, err := os.UserHomeDir()
	if err != nil {
		return rep, fmt.Errorf("读取用户主目录失败: %w", err)
	}
	binDir := filepath.Dir(paths.shimScript)
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		return rep, fmt.Errorf("创建 %s 失败: %w", binDir, err)
	}
	for _, dir := range []string{filepath.Dir(paths.tnsFile), paths.sessionsDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return rep, fmt.Errorf("创建 %s 失败: %w", dir, err)
		}
	}

	scripts := []struct {
		name string
		dest string
		mode os.FileMode
	}{
		{bastionShimName, paths.shimScript, 0o755},
		{bastionDataGripName, filepath.Join(binDir, bastionDataGripName), 0o711},
		{bastionDBXName, filepath.Join(binDir, bastionDBXName), 0o755},
	}
	for _, s := range scripts {
		raw, err := bastionShimFS.ReadFile("bastionshim/" + s.name)
		if err != nil {
			return rep, fmt.Errorf("读取内嵌脚本 %s 失败: %w", s.name, err)
		}
		body := strings.ReplaceAll(string(raw), "{{HOME}}", home)
		changed, err := installBastionFile(s.dest, []byte(body), s.mode)
		if err != nil {
			return rep, err
		}
		switch changed {
		case "written":
			rep.Steps = append(rep.Steps, "已安装 "+s.dest)
		case "backed-up":
			rep.Steps = append(rep.Steps, "已更新 "+s.dest+"（旧文件已备份）")
			rep.Backuped = true
		default:
			rep.Steps = append(rep.Steps, "已是最新 "+s.dest)
		}
	}

	stub := []byte("#!/bin/bash\n" +
		"# DBeaver launcher intercepted by bastion-shim.\n" +
		"# Original binary: " + paths.dbeaverOrig + "\n" +
		"exec " + quoteShell(paths.shimScript) + " \"$@\"\n")
	if !fileExists(paths.dbeaverBin) {
		return rep, fmt.Errorf("未找到 DBeaver 启动器: %s", paths.dbeaverBin)
	}
	if isShimStub(paths.dbeaverBin) {
		if current, err := os.ReadFile(paths.dbeaverBin); err == nil && string(current) != string(stub) {
			if err := writeFileAtomic(paths.dbeaverBin, stub, 0o755); err != nil {
				return rep, err
			}
			rep.Steps = append(rep.Steps, "已更新 DBeaver 启动 stub")
		} else {
			rep.Steps = append(rep.Steps, "DBeaver 启动 stub 已就绪")
		}
		if !fileExists(paths.dbeaverOrig) {
			rep.Steps = append(rep.Steps, "注意："+paths.dbeaverOrig+" 不存在，手动打开 DBeaver 会失败")
		}
		return rep, nil
	}

	// Keep whatever already sits at dbeaver.orig; a DBeaver update can leave
	// an old copy there while the launcher is the fresh binary again.
	if fileExists(paths.dbeaverOrig) {
		bak := paths.dbeaverOrig + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.Rename(paths.dbeaverOrig, bak); err != nil {
			return rep, fmt.Errorf("备份 %s 失败: %w", paths.dbeaverOrig, err)
		}
		rep.Steps = append(rep.Steps, "旧 "+filepath.Base(paths.dbeaverOrig)+" 备份为 "+filepath.Base(bak))
		rep.Backuped = true
	}
	if err := os.Rename(paths.dbeaverBin, paths.dbeaverOrig); err != nil {
		return rep, fmt.Errorf("改名 %s 为 %s 失败: %w", paths.dbeaverBin, paths.dbeaverOrig, err)
	}
	rep.Steps = append(rep.Steps, "已把原 DBeaver 启动器改名为 "+paths.dbeaverOrig)
	if err := writeFileAtomic(paths.dbeaverBin, stub, 0o755); err != nil {
		return rep, err
	}
	rep.Steps = append(rep.Steps, "已写入 DBeaver 启动 stub")
	return rep, nil
}

// installBastionFile writes one helper script. It returns "kept" when the file
// already has exactly this content, "written" when it is new, and
// "backed-up" when an older different copy was renamed aside first.
func installBastionFile(path string, data []byte, mode os.FileMode) (string, error) {
	if current, err := os.ReadFile(path); err == nil {
		if string(current) == string(data) {
			if err := os.Chmod(path, mode); err != nil {
				return "", fmt.Errorf("设置权限 %s 失败: %w", path, err)
			}
			return "kept", nil
		}
		bak := path + ".bak-" + time.Now().Format("20060102-150405")
		if err := os.Rename(path, bak); err != nil {
			return "", fmt.Errorf("备份 %s 失败: %w", path, err)
		}
		if err := writeFileAtomic(path, data, mode); err != nil {
			return "", err
		}
		return "backed-up", nil
	}
	if err := writeFileAtomic(path, data, mode); err != nil {
		return "", err
	}
	return "written", nil
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("写入 %s 失败: %w", path, err)
	}
	if err := os.Chmod(tmp, mode); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("设置权限 %s 失败: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("替换 %s 失败: %w", path, err)
	}
	return nil
}

func quoteShell(s string) string {
	if !strings.ContainsAny(s, " \t\"$`\\") {
		return s
	}
	return "\"" + strings.ReplaceAll(s, "\"", "\\\"") + "\""
}
