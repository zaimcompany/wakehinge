package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func runDesktop() error {
	executable, err := os.Executable()
	if err != nil {
		return err
	}
	launcher := filepath.Join(filepath.Dir(executable), "wakehinge-gtk")
	if _, err := os.Stat(launcher); err != nil {
		launcher, err = exec.LookPath("wakehinge-gtk")
		if err != nil {
			return errors.New("WakeHinge masaüstü arayüzü bulunamadı. Dağıtım paketini kurun.")
		}
	}
	return syscall.Exec(launcher, []string{launcher}, os.Environ())
}

func showError(message string) {
	if zenity, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command(zenity, "--error", "--title=WakeHinge", "--text="+message, "--no-markup").Run()
	}
}
