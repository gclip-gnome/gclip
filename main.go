// gclip: a simple GNOME-style clipboard history in a single binary.
package main

import (
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"syscall"
)

const (
	appID   = "io.github.gclip"
	version = "1.2"
)

func init() { runtime.LockOSThread() } // GTK must stay on the main thread

func main() {
	args := os.Args[1:]
	var command string
	if len(args) > 0 {
		command = args[0]
	}
	var err error
	switch {
	case command == "--version", command == "version":
		fmt.Println("gclip", version)
	case command == "uninstall":
		err = uninstall()
	case command == "setup-shortcut":
		err = setupShortcut(installPaths().bin)
	case command == "install", command == "" && !isInstalledCopy():
		// Double-clicked from a download: install, then open the installed copy.
		err = install()
		notice := "Installed. Log out and log back in to finish."
		if err != nil {
			notice = "Installation had a problem: " + err.Error()
			fmt.Fprintln(os.Stderr, notice)
		}
		if _, e := os.Stat(installPaths().bin); e == nil {
			cmd := exec.Command(installPaths().bin, "--notice", notice)
			cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
			cmd.Stderr = os.Stderr
			err = cmd.Start()
		}
	default:
		args := slices.Clone(os.Args)
		os.Exit(runApp(args))
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "gclip:", err)
		os.Exit(1)
	}
}
