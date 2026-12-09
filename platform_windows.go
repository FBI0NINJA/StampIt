//go:build windows

package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

var (
	kernel32       = syscall.NewLazyDLL("kernel32.dll")
	user32         = syscall.NewLazyDLL("user32.dll")
	shell32        = syscall.NewLazyDLL("shell32.dll")
	procConsoleWnd = kernel32.NewProc("GetConsoleWindow")
	procShowWindow = user32.NewProc("ShowWindow")
	procShellExec  = shell32.NewProc("ShellExecuteW")
)

// hideConsole hides the console window the program starts with.
func hideConsole() {
	h, _, _ := procConsoleWnd.Call()
	if h != 0 {
		procShowWindow.Call(h, 0) // SW_HIDE
	}
}

// openURLWindows opens the address in the default browser.
func openURLWindows(url string) {
	op, _ := syscall.UTF16PtrFromString("open")
	target, _ := syscall.UTF16PtrFromString(url)
	procShellExec.Call(0, uintptr(unsafe.Pointer(op)), uintptr(unsafe.Pointer(target)), 0, 0, 1)
}

func runPowerShell(script string) (string, error) {
	cmd := exec.Command("powershell", "-NoProfile", "-STA", "-Command", script)
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return "", errors.New("the dialog did not open")
	}
	line := strings.TrimSpace(strings.SplitN(out.String(), "\n", 2)[0])
	if line == "" {
		return "", errors.New("nothing was chosen")
	}
	return line, nil
}

// pickFolder opens the Windows folder picker.
func pickFolder() (string, error) {
	return runPowerShell(`Add-Type -AssemblyName System.Windows.Forms | Out-Null
$f = New-Object System.Windows.Forms.FolderBrowserDialog
$f.Description = "Choose the folder that holds the files"
$f.ShowNewFolderButton = $false
if ($f.ShowDialog() -eq "OK") { Write-Output $f.SelectedPath }`)
}

// pickFile opens the Windows file picker.
func pickFile() (string, error) {
	return runPowerShell(`Add-Type -AssemblyName System.Windows.Forms | Out-Null
$f = New-Object System.Windows.Forms.OpenFileDialog
$f.Title = "Choose a file"
if ($f.ShowDialog() -eq "OK") { Write-Output $f.FileName }`)
}

// readExtra reads the access and creation dates Windows keeps for a file.
func readExtra(path string, info os.FileInfo) (time.Time, time.Time, bool) {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return info.ModTime(), time.Time{}, false
	}
	var d syscall.Win32FileAttributeData
	if err := syscall.GetFileAttributesEx(p, syscall.GetFileExInfoStandard, (*byte)(unsafe.Pointer(&d))); err != nil {
		return info.ModTime(), time.Time{}, false
	}
	return time.Unix(0, d.LastAccessTime.Nanoseconds()), time.Unix(0, d.CreationTime.Nanoseconds()), true
}

// writeTimes sets the dates that the rule picked.
func writeTimes(path string, t Times, f Fields) error {
	if !f.Mod && !f.Acc && !f.Cre {
		return nil
	}
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(p, syscall.FILE_WRITE_ATTRIBUTES,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return errors.New("Windows would not let the dates be changed on this file")
	}
	defer syscall.CloseHandle(h)
	var c, a, m *syscall.Filetime
	if f.Cre && t.HasCre {
		ft := syscall.NsecToFiletime(t.Cre.UnixNano())
		c = &ft
	}
	if f.Acc {
		ft := syscall.NsecToFiletime(t.Acc.UnixNano())
		a = &ft
	}
	if f.Mod {
		ft := syscall.NsecToFiletime(t.Mod.UnixNano())
		m = &ft
	}
	if err := syscall.SetFileTime(h, c, a, m); err != nil {
		return errors.New("Windows would not let the dates be changed on this file")
	}
	return nil
}

func attrBits(a Attrs) uint32 {
	var b uint32 = syscall.FILE_ATTRIBUTE_NORMAL
	if a.ReadOnly {
		b |= syscall.FILE_ATTRIBUTE_READONLY
	}
	if a.Hidden {
		b |= syscall.FILE_ATTRIBUTE_HIDDEN
	}
	if a.System {
		b |= syscall.FILE_ATTRIBUTE_SYSTEM
	}
	if a.Archive {
		b |= syscall.FILE_ATTRIBUTE_ARCHIVE
	}
	return b
}

func readAttrs(path string, info os.FileInfo) Attrs {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return Attrs{}
	}
	bits, err := syscall.GetFileAttributes(p)
	if err != nil {
		return Attrs{}
	}
	return Attrs{
		ReadOnly: bits&syscall.FILE_ATTRIBUTE_READONLY != 0,
		Hidden:   bits&syscall.FILE_ATTRIBUTE_HIDDEN != 0,
		System:   bits&syscall.FILE_ATTRIBUTE_SYSTEM != 0,
		Archive:  bits&syscall.FILE_ATTRIBUTE_ARCHIVE != 0,
	}
}

func writeAttrs(path string, a Attrs) error {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	if err := syscall.SetFileAttributes(p, attrBits(a)); err != nil {
		return errors.New("Windows would not let the attributes be changed on this file")
	}
	return nil
}
