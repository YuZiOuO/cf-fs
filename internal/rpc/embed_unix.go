//go:build !windows

package rpc

import "os/exec"

func hideWindow(_ *exec.Cmd) {}
