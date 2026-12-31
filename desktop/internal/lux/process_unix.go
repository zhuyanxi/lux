//go:build unix

package lux

import (
	"os"
	"os/exec"
	"syscall"
)

// prepare gives the worker a process group, so that ffmpeg is killed with it.
func prepare(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}

func exitTree() {
	if syscall.Getpgrp() == os.Getpid() {
		syscall.Kill(0, syscall.SIGKILL) // nolint
	}
	os.Exit(1)
}
