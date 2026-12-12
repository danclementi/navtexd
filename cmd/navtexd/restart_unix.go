//go:build !windows

package main

import (
	"os"
	"syscall"
)

func respawn(exe string) error { return syscall.Exec(exe, os.Args, os.Environ()) }
