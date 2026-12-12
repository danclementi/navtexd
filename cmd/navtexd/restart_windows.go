//go:build windows

package main

import (
	"os"
	"os/exec"
)

// respawn starts the new program in the same console and returns; main then ends.
func respawn(exe string) error {
	c := exec.Command(exe, os.Args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	return c.Start()
}
