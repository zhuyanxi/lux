//go:build !unix

package lux

import (
	"os"
	"os/exec"
)

func prepare(*exec.Cmd) {}

func exitTree() { os.Exit(1) }
