//go:build windows

package ignite

import (
	"context"
	"os/exec"
	"testing"
)

func TestPlatformCommandHidesWindow(t *testing.T) {
	cases := []struct {
		name string
		cmd  *exec.Cmd
	}{
		{
			name: "executable",
			cmd:  platformCommand(context.Background(), "java.exe", "-version"),
		},
		{
			name: "batch",
			cmd:  platformCommand(context.Background(), `C:\tools\mvn.cmd`, "-v"),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if tc.cmd.SysProcAttr == nil {
				t.Fatal("SysProcAttr is nil")
			}
			if !tc.cmd.SysProcAttr.HideWindow {
				t.Fatal("expected HideWindow=true")
			}
			if tc.cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
				t.Fatalf("expected CREATE_NO_WINDOW in CreationFlags, got 0x%x", tc.cmd.SysProcAttr.CreationFlags)
			}
		})
	}
}

func TestSetProcessGroupPreservesHideWindow(t *testing.T) {
	cmd := exec.Command("java.exe", "-version")
	setProcessGroup(cmd)
	if cmd.SysProcAttr == nil {
		t.Fatal("SysProcAttr is nil")
	}
	if !cmd.SysProcAttr.HideWindow {
		t.Fatal("expected HideWindow=true")
	}
	if cmd.SysProcAttr.CreationFlags&createNoWindow == 0 {
		t.Fatalf("expected CREATE_NO_WINDOW in CreationFlags, got 0x%x", cmd.SysProcAttr.CreationFlags)
	}
	if cmd.SysProcAttr.CreationFlags&createNewProcessGroup == 0 {
		t.Fatalf("expected CREATE_NEW_PROCESS_GROUP in CreationFlags, got 0x%x", cmd.SysProcAttr.CreationFlags)
	}
}
