//go:build linux

package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

var (
	viewerMu      sync.Mutex
	viewerActive  bool
	viewerPGID    int
	viewerProfile = filepath.Join(os.TempDir(), "lancast-viewer-profile")
)

func setBroadcastViewer(active bool, targetURL string) {
	viewerMu.Lock()
	defer viewerMu.Unlock()

	if !active {
		pgid := viewerPGID
		viewerActive = false
		viewerPGID = 0
		if pgid > 0 {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
		// Fallback sweep for any forked browser process using our isolated profile
		if pkill, err := exec.LookPath("pkill"); err == nil {
			_ = exec.Command(pkill, "-f", "lancast-viewer-profile").Run()
		}
		log.Println("[Viewer] Tam ekran yayın penceresi kapatıldı, masaüstüne dönüldü")
		return
	}

	if viewerActive {
		return
	}

	_ = os.MkdirAll(viewerProfile, 0o755)

	var cmd *exec.Cmd
	for _, bin := range []string{"chromium", "chromium-browser", "google-chrome", "microsoft-edge"} {
		if p, err := exec.LookPath(bin); err == nil {
			cmd = exec.Command(
				p,
				"--kiosk", targetURL,
				"--new-window",
				"--user-data-dir="+viewerProfile,
				"--autoplay-policy=no-user-gesture-required",
				"--no-first-run",
				"--no-default-browser-check",
				"--disable-infobars",
				"--disable-session-crashed-bubble",
			)
			break
		}
	}
	if cmd == nil {
		if p, err := exec.LookPath("firefox"); err == nil {
			cmd = exec.Command(p, "--kiosk", "--new-instance", "-profile", viewerProfile, targetURL)
		}
	}
	if cmd == nil {
		_ = openURLInBrowser(targetURL)
		viewerActive = true
		return
	}

	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		log.Printf("[Viewer] Kiosk tarayıcı başlatılamadı: %v", err)
		_ = openURLInBrowser(targetURL)
		viewerActive = true
		return
	}

	viewerActive = true
	viewerPGID = cmd.Process.Pid
	log.Printf("[Viewer] Tam ekran yayın penceresi açıldı (pgid=%d, url=%s)", viewerPGID, targetURL)

	// Raise window above all others on X11 desktops when wmctrl is installed
	if wmctrl, err := exec.LookPath("wmctrl"); err == nil {
		go func() {
			for i := 0; i < 6; i++ {
				time.Sleep(400 * time.Millisecond)
				_ = exec.Command(wmctrl, "-r", "LANcast", "-b", "add,above,fullscreen").Run()
			}
		}()
	}

	go func() {
		_ = cmd.Wait()
	}()
}
