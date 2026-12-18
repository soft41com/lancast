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

type agentConfig struct {
	Server        string `json:"server"`
	LastServer    string `json:"lastServer,omitempty"`
	PIN           string `json:"pin"`
	Name          string `json:"name"`
	DiscoveryPort int    `json:"discoveryPort"`
	ThumbMs       int    `json:"thumbMs"`
	RemoteFPS     int    `json:"remoteFps"`
}

func loadConfigFile(path string) (agentConfig, bool) {
	var cfg agentConfig
	data, err := os.ReadFile(path)
	if err != nil {
		return cfg, false
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return cfg, false
	}
	return cfg, true
}

func saveConfigFile(path string, cfg agentConfig) error {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, data, 0o644)
}

func sameFilePath(a, b string) bool {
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

func copyFileWithRetry(src, dst string) error {
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		if attempt > 0 {
			time.Sleep(350 * time.Millisecond)
		}
		if err := copyFileOnce(src, dst); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func copyFileOnce(src, dst string) error {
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

// mergeSidecarConfig checks if a config.json sits next to the launched binary (e.g. on a USB drive)
// so a teacher can pre-configure a custom PIN or server IP for double-click deployment across 30 PCs.
func mergeSidecarConfig(exePath string, base agentConfig, explicitFlags map[string]bool) agentConfig {
	dir := filepath.Dir(exePath)
	for _, fname := range []string{"lancast-config.json", "config.json"} {
		if sidecar, ok := loadConfigFile(filepath.Join(dir, fname)); ok {
			if !explicitFlags["server"] && sidecar.Server != "" {
				base.Server = sidecar.Server
			}
			if !explicitFlags["pin"] && sidecar.PIN != "" {
				base.PIN = sidecar.PIN
			}
			if !explicitFlags["name"] && sidecar.Name != "" {
				base.Name = sidecar.Name
			}
			if !explicitFlags["discovery-port"] && sidecar.DiscoveryPort > 0 {
				base.DiscoveryPort = sidecar.DiscoveryPort
			}
			if !explicitFlags["thumb-ms"] && sidecar.ThumbMs >= 500 {
				base.ThumbMs = sidecar.ThumbMs
			}
			if !explicitFlags["remote-fps"] && sidecar.RemoteFPS >= 2 {
				base.RemoteFPS = sidecar.RemoteFPS
			}
			break
		}
	}
	return base
}

// ensureInstalledAndAutoStart installs the agent on first run from any folder/USB,
// registers OS autostart, starts the installed copy in background, and returns handedOff=true.
func ensureInstalledAndAutoStart(cfg agentConfig, explicitFlags map[string]bool, noInstall bool) (bool, agentConfig) {
	if noInstall {
		return false, cfg
	}

	currentExe, err := os.Executable()
	if err != nil {
		log.Printf("[Install] Çalışan dosya yolu alınamadı: %v", err)
		return false, cfg
	}

	installDir, installedBin, configPath, err := getInstallPaths()
	if err != nil {
		log.Printf("[Install] Kurulum klasörü belirlenemedi: %v", err)
		return false, cfg
	}

	// Already running from permanent install path -> load saved config & verify autostart
	if sameFilePath(currentExe, installedBin) {
		if saved, ok := loadConfigFile(configPath); ok {
			if !explicitFlags["server"] && saved.Server != "" {
				cfg.Server = saved.Server
			}
			if saved.LastServer != "" {
				cfg.LastServer = saved.LastServer
			}
			if !explicitFlags["pin"] && saved.PIN != "" {
				cfg.PIN = saved.PIN
			}
			if !explicitFlags["name"] && saved.Name != "" {
				cfg.Name = saved.Name
			}
			if !explicitFlags["discovery-port"] && saved.DiscoveryPort > 0 {
				cfg.DiscoveryPort = saved.DiscoveryPort
			}
			if !explicitFlags["thumb-ms"] && saved.ThumbMs >= 500 {
				cfg.ThumbMs = saved.ThumbMs
			}
			if !explicitFlags["remote-fps"] && saved.RemoteFPS >= 2 {
				cfg.RemoteFPS = saved.RemoteFPS
			}
		}
		// Self-heal autostart registration in case it was cleared
		_ = registerAutoStart(installedBin)
		return false, cfg
	}

	// First-time run (or upgrade from USB / Desktop / Downloads): install permanently!
	cfg = mergeSidecarConfig(currentExe, cfg, explicitFlags)

	// If upgrading an already-installed agent and user didn't pass custom flags, preserve previous config
	if existing, ok := loadConfigFile(configPath); ok {
		if !explicitFlags["server"] && cfg.Server == "" && existing.Server != "" {
			cfg.Server = existing.Server
		}
		if existing.LastServer != "" {
			cfg.LastServer = existing.LastServer
		}
		if !explicitFlags["pin"] && existing.PIN != "" && cfg.PIN == "1234" {
			cfg.PIN = existing.PIN
		}
		if !explicitFlags["name"] && existing.Name != "" {
			cfg.Name = existing.Name
		}
	}

	log.Printf("[Install] LANcast Öğrenci Ajanı kuruluyor -> %s", installedBin)

	if err := os.MkdirAll(installDir, 0o755); err != nil {
		log.Printf("[Install] Kurulum klasörü oluşturulamadı: %v", err)
		return false, cfg
	}

	// Stop any previously installed copy so we can overwrite cleanly
	stopInstalledAgent(installedBin)
	time.Sleep(300 * time.Millisecond)

	if err := copyFileWithRetry(currentExe, installedBin); err != nil {
		log.Printf("[Install] Dosya kopyalanamadı (%v), geçici modda devam ediliyor...", err)
		return false, cfg
	}

	if err := saveConfigFile(configPath, cfg); err != nil {
		log.Printf("[Install] Yapılandırma kaydedilemedi: %v", err)
	}

	if err := registerAutoStart(installedBin); err != nil {
		log.Printf("[Install] Otomatik başlatma kaydı hatası: %v", err)
	} else {
		log.Printf("[Install] Otomatik başlatma başarıyla kaydedildi.")
	}

	if err := launchDetached(installedBin); err != nil {
		log.Printf("[Install] Kurulu ajan başlatılamadı (%v), doğrudan devam ediliyor...", err)
		return false, cfg
	}

	log.Printf("[Install] Kurulum tamamlandı! Arka planda çalışıyor.")
	notice := fmt.Sprintf(
		"LANcast Öğrenci Ajanı başarıyla kuruldu!\n\nKurulum Konumu:\n%s\n\nBilgisayar her açıldığında öğretmen sunucusuna otomatik bağlanacaktır.\n(USB bellekten çalıştırdıysanız güvenle çıkarabilirsiniz.)",
		installedBin,
	)
	showDesktopMessage("LANcast Kurulum Tamamlandı", notice, "")
	return true, cfg
}

func runUninstall() {
	installDir, installedBin, _, err := getInstallPaths()
	if err != nil {
		log.Fatalf("Kaldırma hatası: %v", err)
	}

	_ = unregisterAutoStart()
	stopInstalledAgent(installedBin)
	time.Sleep(350 * time.Millisecond)

	currentExe, _ := os.Executable()
	if !sameFilePath(currentExe, installedBin) {
		_ = os.RemoveAll(installDir)
	} else {
		// If uninstalling from the installed binary itself, remove config and autostart
		_ = os.Remove(filepath.Join(installDir, "config.json"))
	}

	log.Println("[Uninstall] LANcast Öğrenci Ajanı kaldırıldı.")
	showDesktopMessage("LANcast Kaldırıldı", "LANcast Öğrenci Ajanı ve otomatik başlatma kaydı bu bilgisayardan kaldırıldı.", "")
}
