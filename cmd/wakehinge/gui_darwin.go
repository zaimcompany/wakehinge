package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
)

func runDesktop() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	bundle := filepath.Dir(filepath.Dir(filepath.Dir(executable)))
	if filepath.Ext(bundle) != ".app" {
		return errors.New("WakeHinge.app paketini Finder’dan açın.")
	}
	return exec.Command("/usr/bin/open", "-a", bundle).Run()
}

func showError(message string) {
	_ = exec.Command("/usr/bin/osascript", "-e", `on run argv
display alert "WakeHinge" message (item 1 of argv)
end run`, "--", message).Run()
}
