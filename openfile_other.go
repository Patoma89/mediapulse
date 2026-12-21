//go:build !windows

package main

import (
	"os/exec"
	"runtime"
)

func openPathWithOS(clean string) error {
	if runtime.GOOS == "darwin" {
		return exec.Command("open", clean).Start()
	}
	return exec.Command("xdg-open", clean).Start()
}
