//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func hideConsole() {}

func openURLWindows(url string) {}

func pickFolder() (string, error) {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("osascript", "-e", `POSIX path of (choose folder with prompt "Choose the folder that holds the files")`).Output()
		if err != nil {
			return "", errors.New("no folder was chosen")
		}
		return strings.TrimSpace(string(out)), nil
	}
	out, err := exec.Command("zenity", "--file-selection", "--directory", "--title=Choose the folder that holds the files").Output()
	if err != nil {
		return "", errors.New("no folder dialog here, type the path instead")
	}
	return strings.TrimSpace(string(out)), nil
}

func pickFile() (string, error) {
	if runtime.GOOS == "darwin" {
		out, err := exec.Command("osascript", "-e", `POSIX path of (choose file with prompt "Choose a file")`).Output()
		if err != nil {
			return "", errors.New("no file was chosen")
		}
		return strings.TrimSpace(string(out)), nil
	}
	out, err := exec.Command("zenity", "--file-selection", "--title=Choose a file").Output()
	if err != nil {
		return "", errors.New("no file dialog here, type the path instead")
	}
	return strings.TrimSpace(string(out)), nil
}

// readExtra has no creation date to report outside Windows.
func readExtra(path string, info os.FileInfo) (time.Time, time.Time, bool) {
	return info.ModTime(), time.Time{}, false
}

func writeTimes(path string, t Times, f Fields) error {
	if f.Cre && t.HasCre {
		return errors.New("creation dates can be changed on Windows only")
	}
	if err := os.Chtimes(path, t.Acc, t.Mod); err != nil {
		return errors.New("the dates on this file could not be changed")
	}
	return nil
}

func readAttrs(path string, info os.FileInfo) Attrs {
	return Attrs{ReadOnly: info.Mode().Perm()&0o200 == 0}
}

func writeAttrs(path string, a Attrs) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	m := info.Mode().Perm()
	if a.ReadOnly {
		m &^= 0o222
	} else {
		m |= 0o200
	}
	return os.Chmod(path, m)
}
