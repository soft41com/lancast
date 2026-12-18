//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

var (
	procCreateMutexW = kernel32.NewProc("CreateMutexW")
	procCloseHandle  = kernel32.NewProc("CloseHandle")
	singletonHandle  uintptr
)

const (
	errAlreadyExists = 183
	detachedProcess  = 0x00000008
)

func isWindowsAdmin() bool {
	f, err := os.Open("\\\\.\\PHYSICALDRIVE0")
	if err != nil {
		return false
	}
	_ = f.Close()
	return true
}

func getInstallPaths() (installDir, installedBin, configPath string, err error) {
	var base string
	if isWindowsAdmin() {
		base = os.Getenv("ProgramData")
		if base == "" {
			base = `C:\ProgramData`
		}
	} else {
		base = os.Getenv("LOCALAPPDATA")
		if base == "" {
			home, hErr := os.UserHomeDir()
			if hErr != nil {
				return "", "", "", hErr
			}
			base = filepath.Join(home, "AppData", "Local")
		}
	}
	installDir = filepath.Join(base, "LANcast")
	installedBin = filepath.Join(installDir, "lancast-agent-bg.exe")
	configPath = filepath.Join(installDir, "config.json")
	return installDir, installedBin, configPath, nil
}

func registerAutoStart(exePath string) error {
	regKey := `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`
	if isWindowsAdmin() {
		regKey = `HKLM\Software\Microsoft\Windows\CurrentVersion\Run`
	}
	val := fmt.Sprintf(`"%s"`, exePath)
	cmd := exec.Command("reg.exe", "add", regKey, "/v", "LANcastAgent", "/t", "REG_SZ", "/d", val, "/f")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func unregisterAutoStart() error {
	for _, regKey := range []string{
		`HKCU\Software\Microsoft\Windows\CurrentVersion\Run`,
		`HKLM\Software\Microsoft\Windows\CurrentVersion\Run`,
	} {
		cmd := exec.Command("reg.exe", "delete", regKey, "/v", "LANcastAgent", "/f")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		_ = cmd.Run()
	}
	return nil
}

func stopInstalledAgent(installedBin string) {
	escaped := strings.ReplaceAll(installedBin, "'", "''")
	ps := fmt.Sprintf(
		`$me = %d; Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object { $_.ExecutablePath -ieq '%s' -and $_.ProcessId -ne $me } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }`,
		os.Getpid(),
		escaped,
	)
	_, _ = runHiddenPowerShell(ps)
}

func launchDetached(exePath string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP | detachedProcess,
	}
	return cmd.Start()
}

func acquireSingleInstance() bool {
	namePtr, err := syscall.UTF16PtrFromString("Local\\LANcastStudentAgentSingleton")
	if err != nil {
		return true
	}
	h, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if h == 0 {
		return true
	}
	if errno, ok := lastErr.(syscall.Errno); ok && errno == errAlreadyExists {
		return false
	}
	singletonHandle = h
	return true
}

func releaseSingleInstance() {
	if singletonHandle != 0 {
		_, _, _ = procCloseHandle.Call(singletonHandle)
		singletonHandle = 0
	}
}

func applyBinarySwap(currentExe, tmpPath string) error {
	oldPath := currentExe + ".old"
	_ = os.Remove(oldPath)
	// Windows allows renaming a running executable so we can place the new binary at currentExe
	if err := os.Rename(currentExe, oldPath); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, currentExe); err != nil {
		// Rollback so the student PC is never left without an agent binary
		_ = os.Rename(oldPath, currentExe)
		return err
	}
	return nil
}
