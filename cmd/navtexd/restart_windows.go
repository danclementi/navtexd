//go:build windows

package main

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
)

// respawn starts the new program in the same console and waits for it, then ends with its exit code. Windows has no exec:
// if this process ended at once, the shell that started it (Command Prompt, PowerShell) would take the console back while
// the new program kept running behind it, so the keyboard and Ctrl-C would go to the shell, not to navtexd. Waiting keeps
// this process the one the shell waits for; it has already let go of the data folder, the database and the web port.
// Ctrl-C and Ctrl-Break reach both processes: the new one stops, this one takes no notice and ends when it has. (Ignoring
// the signal would not do: a Go program on Windows that ignores Ctrl-C is ended by it.)
func respawn(exe string) error {
	quiet := make(chan os.Signal, 4)
	signal.Notify(quiet, os.Interrupt, syscall.SIGTERM)
	go func() {
		for range quiet {
		}
	}()
	c := exec.Command(exe, os.Args[1:]...)
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Start(); err != nil {
		return err
	}
	c.Wait()
	code := 0
	if c.ProcessState != nil {
		code = c.ProcessState.ExitCode()
	}
	os.Exit(code)
	return nil
}
