package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// restartedEnv is set in the environment of a program restarted after an upgrade, so that it does not open another
// browser tab (the open page reconnects by itself).
const restartedEnv = "NAVTEXD_RESTARTED"

// programFile is the path of the program file, found at startup: once an upgrade has renamed the running file, the
// system reports the new name (navtexd.old), not the path the new version is at.
func programFile() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, e := filepath.EvalSymlinks(exe); e == nil {
		exe = real
	}
	return exe
}

// restart starts the program file exe again with the same arguments; called last, after the data folder has been
// released and the web server closed. On Linux and macOS the process is replaced (it keeps its process id, so a service
// manager such as systemd sees no change); on Windows a new process is started and this one ends.
func restart(exe string) {
	if exe == "" {
		fmt.Fprintln(os.Stderr, "navtexd: cannot restart: the program file is not known - start it again yourself")
		os.Exit(1)
	}
	os.Setenv(restartedEnv, "1")
	fmt.Println("restarting", exe)
	if err := respawn(exe); err != nil {
		fmt.Fprintln(os.Stderr, "navtexd: cannot restart:", err, "- start it again yourself")
		os.Exit(1)
	}
}
