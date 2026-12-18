//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

var lockFileHandle *os.File

func getInstallPaths() (installDir, installedBin, configPath string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", "", err
	}
	installDir = filepath.Join(home, ".local", "share", "lancast")
	installedBin = filepath.Join(installDir, "lancast-agent")
	configPath = filepath.Join(installDir, "config.json")
	return installDir, installedBin, configPath, nil
}

func getAutostartDesktopPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "autostart", "lancast-agent.desktop"), nil
}

func registerAutoStart(exePath string) error {
	desktopPath, err := getAutostartDesktopPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(desktopPath), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=LANcast Ogrenci Ajani
Comment=Bilisim Sinifi Kontrol Ajani
Exec="%s"
Terminal=false
Hidden=false
X-GNOME-Autostart-enabled=true
`, exePath)
	return os.WriteFile(desktopPath, []byte(content), 0o644)
}

func unregisterAutoStart() error {
	desktopPath, err := getAutostartDesktopPath()
	if err != nil {
		return err
	}
	return os.Remove(desktopPath)
}

func stopInstalledAgent(installedBin string) {
	pidPath := filepath.Join(filepath.Dir(installedBin), "agent.pid")
	data, err := os.ReadFile(pidPath)
	if err != nil {
		return
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil || pid <= 0 || pid == os.Getpid() {
		return
	}
	if proc, err := os.FindProcess(pid); err == nil {
		_ = proc.Signal(syscall.SIGTERM)
	}
}

func launchDetached(exePath string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setsid: true,
	}
	return cmd.Start()
}

func acquireSingleInstance() bool {
	installDir, _, _, err := getInstallPaths()
	if err != nil {
		return true
	}
	_ = os.MkdirAll(installDir, 0o755)
	lockPath := filepath.Join(installDir, "agent.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return false
	}
	lockFileHandle = f
	pidPath := filepath.Join(installDir, "agent.pid")
	_ = os.WriteFile(pidPath, []byte(strconv.Itoa(os.Getpid())), 0o644)
	return true
}

func releaseSingleInstance() {
	if lockFileHandle != nil {
		_ = syscall.Flock(int(lockFileHandle.Fd()), syscall.LOCK_UN)
		_ = lockFileHandle.Close()
		lockFileHandle = nil
	}
}

func applyBinarySwap(currentExe, tmpPath string) error {
	if err := os.Chmod(tmpPath, 0o755); err != nil {
		return err
	}
	return os.Rename(tmpPath, currentExe)
}
