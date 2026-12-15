//go:build !windows

package rpc

import (
	_ "embed"
	"os/exec"
)

//go:embed bin/cf-fs-rpc
var embeddedRPC []byte

const embeddedName = "cf-fs-rpc"

func hideWindow(_ *exec.Cmd) {}
