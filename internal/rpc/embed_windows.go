//go:build windows

package rpc

import (
	_ "embed"
	"os/exec"
	"syscall"
)

//go:embed bin/cf-fs-rpc.exe.zst
var embeddedRPC []byte

const embeddedName = "cf-fs-rpc.exe"

func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
}
