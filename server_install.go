package main

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type serverConfig struct {
	Port              int    `json:"port"`
	UDPMin            uint   `json:"udpMin"`
	UDPMax            uint   `json:"udpMax"`
	DiscoveryPort     int    `json:"discoveryPort"`
	PIN               string `json:"pin"`
	RequireTeacherPin bool   `json:"requireTeacherPin"`
}

func loadServerConfig(path string) (serverConfig, bool) {
	var cfg serverConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, false
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, false
	}
	return cfg, true
}

func saveServerConfig(path string, cfg serverConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func sameServerPath(a, b string) bool {
	absA, errA := filepath.Abs(a)
	absB, errB := filepath.Abs(b)
	if errA != nil || errB != nil {
		return false
	}
	if evalA, err := filepath.EvalSymlinks(absA); err == nil {
		absA = evalA
	}
	if evalB, err := filepath.EvalSymlinks(absB); err == nil {
		absB = evalB
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(absA, absB)
	}
	return absA == absB
}

func copyServerBinary(src, dst string) error {
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		if attempt > 0 {
			time.Sleep(350 * time.Millisecond)
		}
		if err := copyServerFileOnce(src, dst); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func copyServerFileOnce(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	_ = os.Remove(dst)
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if runtime.GOOS != "windows" {
		_ = os.Chmod(dst, 0o755)
	}
	return nil
}

// ensureServerInstalledAndAutoStart installs lancast on first run from dist/ or any folder,
// registers OS autostart on boot, creates a Desktop shortcut to the Teacher Panel,
// starts the installed server silently in background, and opens the Teacher Panel in the browser.
func ensureServerInstalledAndAutoStart(cfg serverConfig, explicitFlags map[string]bool, noInstall bool) (bool, serverConfig, string, string) {
	if noInstall {
		return false, cfg, "", ""
	}

	currentExe, err := os.Executable()
	if err != nil {
		return false, cfg, "", ""
	}

	installDir, installedBin, configPath, err := getServerInstallPaths()
	if err != nil {
		return false, cfg, "", ""
	}

	// Already running from permanent install path -> load saved config & self-heal autostart
	if sameServerPath(currentExe, installedBin) {
		if saved, ok := loadServerConfig(configPath); ok {
			if !explicitFlags["port"] && saved.Port > 0 {
				cfg.Port = saved.Port
			}
			if !explicitFlags["udp-min"] && saved.UDPMin > 0 {
				cfg.UDPMin = saved.UDPMin
			}
			if !explicitFlags["udp-max"] && saved.UDPMax > 0 {
				cfg.UDPMax = saved.UDPMax
			}
			if !explicitFlags["discovery-port"] && saved.DiscoveryPort > 0 {
				cfg.DiscoveryPort = saved.DiscoveryPort
			}
			if !explicitFlags["pin"] && saved.PIN != "" {
				cfg.PIN = saved.PIN
			}
			cfg.RequireTeacherPin = saved.RequireTeacherPin
		}
		_ = registerServerAutoStart(installedBin)
		return false, cfg, filepath.Join(installDir, "server.log"), configPath
	}

	// Preserve existing settings if upgrading an already-installed server without explicit flags
	if existing, ok := loadServerConfig(configPath); ok {
		if !explicitFlags["port"] && existing.Port > 0 {
			cfg.Port = existing.Port
		}
		if !explicitFlags["pin"] && existing.PIN != "" {
			cfg.PIN = existing.PIN
		}
		cfg.RequireTeacherPin = existing.RequireTeacherPin
	}

	if err := os.MkdirAll(installDir, 0o755); err != nil {
		log.Printf("[Install] Sunucu kurulum klasörü oluşturulamadı: %v", err)
		return false, cfg, "", ""
	}

	// Stop any previously running lancast server before replacing binary
	stopInstalledServer(installedBin)
	time.Sleep(400 * time.Millisecond)

	if err := copyServerBinary(currentExe, installedBin); err != nil {
		log.Printf("[Install] Sunucu dosyası kopyalanamadı (%v), geçici modda devam ediliyor...", err)
		return false, cfg, "", ""
	}

	_ = saveServerConfig(configPath, cfg)
	_ = registerServerAutoStart(installedBin)
	_ = createTeacherDesktopShortcut(cfg.Port, installedBin)

	if err := launchServerDetached(installedBin); err != nil {
		log.Printf("[Install] Kurulu sunucu başlatılamadı (%v), doğrudan devam ediliyor...", err)
		return false, cfg, "", ""
	}

	// Give the newly launched server a moment to bind port, then open the Teacher Panel automatically
	time.Sleep(700 * time.Millisecond)
	teacherURL := fmt.Sprintf("http://localhost:%d/teacher", cfg.Port)
	_ = openTeacherPanelInBrowser(teacherURL)
	return true, cfg, "", configPath
}

func runServerUninstall() {
	installDir, installedBin, _, err := getServerInstallPaths()
	if err != nil {
		return
	}
	_ = unregisterServerAutoStart()
	_ = removeTeacherDesktopShortcut()
	stopInstalledServer(installedBin)
	time.Sleep(400 * time.Millisecond)

	currentExe, _ := os.Executable()
	if !sameServerPath(currentExe, installedBin) {
		_ = os.RemoveAll(installDir)
	} else {
		_ = os.Remove(filepath.Join(installDir, "config.json"))
	}
	showServerNotice("LANcast Sunucu Kaldırıldı", "LANcast Öğretmen Sunucusu ve otomatik başlatma kaydı bu bilgisayardan kaldırıldı.")
}
