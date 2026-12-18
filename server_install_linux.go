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

var srvLockFile *os.File

func getServerInstallPaths() (installDir, installedBin, configPath string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", "", err
	}
	installDir = filepath.Join(home, ".local", "share", "lancast-server")
	installedBin = filepath.Join(installDir, "lancast")
	configPath = filepath.Join(installDir, "config.json")
	return installDir, installedBin, configPath, nil
}

func getServerAutostartPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "autostart", "lancast-server.desktop"), nil
}

func registerServerAutoStart(exePath string) error {
	p, err := getServerAutostartPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	content := fmt.Sprintf(`[Desktop Entry]
Type=Application
Name=LANcast Ogretmen Sunucusu
Comment=Bilisim Sinifi Kontrol ve Ekran Paylasim Sunucusu
Exec="%s"
Terminal=false
Hidden=false
X-GNOME-Autostart-enabled=true
`, exePath)
	return os.WriteFile(p, []byte(content), 0o644)
}

func unregisterServerAutoStart() error {
	p, err := getServerAutostartPath()
	if err != nil {
		return err
	}
	return os.Remove(p)
}

func getLinuxDesktopDir() string {
	if out, err := exec.Command("xdg-user-dir", "DESKTOP").Output(); err == nil {
		p := strings.TrimSpace(string(out))
		if p != "" {
			return p
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Desktop")
}

func createTeacherDesktopShortcut(port int, _ string) error {
	desktop := getLinuxDesktopDir()
	if desktop == "" {
		return nil
	}
	p := filepath.Join(desktop, "LANcast-Ogretmen-Paneli.desktop")
	content := fmt.Sprintf(`[Desktop Entry]
Type=Link
Name=LANcast Ogretmen Paneli
URL=http://localhost:%d/teacher
Icon=web-browser
`, port)
	return os.WriteFile(p, []byte(content), 0o755)
}

func removeTeacherDesktopShortcut() error {
	desktop := getLinuxDesktopDir()
	if desktop == "" {
		return nil
	}
	return os.Remove(filepath.Join(desktop, "LANcast-Ogretmen-Paneli.desktop"))
}

func stopInstalledServer(installedBin string) {
	pidPath := filepath.Join(filepath.Dir(installedBin), "server.pid")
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

func launchServerDetached(exePath string) error {
	cmd := exec.Command(exePath)
	cmd.Dir = filepath.Dir(exePath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

func acquireServerSingleInstance() bool {
	installDir, _, _, err := getServerInstallPaths()
	if err != nil {
		return true
	}
	_ = os.MkdirAll(installDir, 0o755)
	f, err := os.OpenFile(filepath.Join(installDir, "server.lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return true
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		return false
	}
	srvLockFile = f
	_ = os.WriteFile(filepath.Join(installDir, "server.pid"), []byte(strconv.Itoa(os.Getpid())), 0o644)
	return true
}

func openTeacherPanelInBrowser(rawURL string) error {
	if p, err := exec.LookPath("xdg-open"); err == nil {
		return exec.Command(p, rawURL).Start()
	}
	return nil
}

func showServerNotice(title, body string) {
	if p, err := exec.LookPath("zenity"); err == nil {
		_ = exec.Command(p, "--info", "--title="+title, "--text="+body, "--no-markup").Start()
	}
}
