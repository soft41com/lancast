//go:build windows

package main

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

var (
	procEnumWindows              = user32.NewProc("EnumWindows")
	procGetWindowTextW           = user32.NewProc("GetWindowTextW")
	procIsWindowVisible          = user32.NewProc("IsWindowVisible")
	procIsIconic                 = user32.NewProc("IsIconic")
	procGetForegroundWindow      = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow      = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop         = user32.NewProc("BringWindowToTop")
	procGetWindowThreadProcessId = user32.NewProc("GetWindowThreadProcessId")
	procAttachThreadInput        = user32.NewProc("AttachThreadInput")
	procAllowSetForegroundWindow = user32.NewProc("AllowSetForegroundWindow")

	viewerMu       sync.Mutex
	viewerActive   bool
	viewerPID      int
	viewerURL      string
	viewerStopCh   chan struct{}
	viewerFoundWin atomic.Bool
	viewerProfile  = filepath.Join(os.TempDir(), "lancast-viewer-profile")

	closeKioskEnumCallback = syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n > 0 {
			title := syscall.UTF16ToString(buf[:n])
			if strings.Contains(title, "LANcast — Öğrenci Ekranı") || strings.Contains(title, "LANcast - Öğrenci") {
				_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
			}
		}
		return 1
	})

	raiseKioskEnumCallback = syscall.NewCallback(func(hwnd uintptr, lParam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		buf := make([]uint16, 256)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 {
			return 1
		}
		title := syscall.UTF16ToString(buf[:n])
		if strings.Contains(title, "LANcast — Öğrenci Ekranı") || strings.Contains(title, "LANcast - Öğrenci") {
			viewerFoundWin.Store(true)
			forceWindowTopmostForeground(hwnd)
		}
		return 1
	})
)

const (
	swRestore = 9
	asfwAny   = ^uintptr(0) // ASFW_ANY (-1)
)

func forceWindowTopmostForeground(hwnd uintptr) {
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swRestore)
	}

	vx, _, _ := procGetSystemMetrics.Call(smXVirtualScreen)
	vy, _, _ := procGetSystemMetrics.Call(smYVirtualScreen)
	vw, _, _ := procGetSystemMetrics.Call(smCXVirtualScreen)
	vh, _, _ := procGetSystemMetrics.Call(smCYVirtualScreen)
	if int32(vw) > 0 && int32(vh) > 0 {
		_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, vx, vy, vw, vh, swpShowWindow)
	} else {
		_, _, _ = procSetWindowPos.Call(hwnd, hwndTopmost, 0, 0, 0, 0, swpNoMove|swpNoSize|swpShowWindow)
	}

	fg, _, _ := procGetForegroundWindow.Call()
	if fg != 0 && fg != hwnd {
		fgTID, _, _ := procGetWindowThreadProcessId.Call(fg, 0)
		curTID, _, _ := procGetCurrentThreadID.Call()
		if fgTID != 0 && curTID != 0 && fgTID != curTID {
			_, _, _ = procAttachThreadInput.Call(curTID, fgTID, 1)
			_, _, _ = procBringWindowToTop.Call(hwnd)
			_, _, _ = procSetForegroundWindow.Call(hwnd)
			_, _, _ = procAttachThreadInput.Call(curTID, fgTID, 0)
			return
		}
	}
	_, _, _ = procBringWindowToTop.Call(hwnd)
	_, _, _ = procSetForegroundWindow.Call(hwnd)
}

func raiseViewerOnce() bool {
	viewerFoundWin.Store(false)
	_, _, _ = procEnumWindows.Call(raiseKioskEnumCallback, 0)
	return viewerFoundWin.Load()
}

func startTopmostEnforcer(stopCh <-chan struct{}) {
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()

		missingCount := 0
		// Fast initial ramp-up (catches the kiosk window the instant it appears)
		for i := 0; i < 24; i++ {
			select {
			case <-stopCh:
				return
			case <-time.After(250 * time.Millisecond):
				if raiseViewerOnce() {
					missingCount = 0
				} else {
					missingCount++
				}
			}
		}

		// Ongoing watchdog: keeps window HWND_TOPMOST and self-heals (re-opens)
		// if a rebooting PC's desktop wasn't ready yet or the kiosk window closed mid-broadcast.
		ticker := time.NewTicker(1 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if raiseViewerOnce() {
					missingCount = 0
				} else {
					missingCount++
					if missingCount >= 5 {
						missingCount = 0
						viewerMu.Lock()
						if viewerActive && viewerURL != "" {
							log.Println("[Viewer] Yayın penceresi bulunamadı, otomatik yeniden açılıyor...")
							launchKioskProcessLocked(viewerURL)
						}
						viewerMu.Unlock()
					}
				}
			}
		}
	}()
}

func findWindowsKioskBrowser() (string, bool) {
	candidates := []string{
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
		filepath.Join(os.Getenv("ProgramFiles"), "BraveSoftware", "Brave-Browser", "Application", "brave.exe"),
	}
	for _, p := range candidates {
		if p != "" {
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				isEdge := strings.Contains(strings.ToLower(p), "msedge.exe")
				return p, isEdge
			}
		}
	}
	for _, name := range []string{"msedge.exe", "chrome.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			return p, strings.Contains(strings.ToLower(p), "msedge.exe")
		}
	}
	return "", false
}

func closeKioskWindowsInstant() {
	_, _, _ = procEnumWindows.Call(closeKioskEnumCallback, 0)
}

func launchKioskProcessLocked(targetURL string) {
	_, _, _ = procAllowSetForegroundWindow.Call(asfwAny)

	browserExe, isEdge := findWindowsKioskBrowser()
	if browserExe == "" {
		_ = openURLInBrowser(targetURL)
		return
	}

	_ = os.MkdirAll(viewerProfile, 0o755)

	args := []string{
		"--kiosk", targetURL,
		"--new-window",
		"--user-data-dir=" + viewerProfile,
		"--autoplay-policy=no-user-gesture-required",
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-infobars",
		"--disable-session-crashed-bubble",
		"--disable-restore-session-state",
		"--disable-background-mode",
		"--disable-features=TranslateUI",
	}
	if isEdge {
		args = append(args, "--edge-kiosk-type=fullscreen", "--no-edge-first-run")
	}

	cmd := exec.Command(browserExe, args...)
	if err := cmd.Start(); err != nil {
		log.Printf("[Viewer] Kiosk tarayıcı başlatılamadı (%v), varsayılan tarayıcı deneniyor...", err)
		_ = openURLInBrowser(targetURL)
		return
	}

	viewerPID = cmd.Process.Pid
	log.Printf("[Viewer] Tam ekran yayın penceresi açıldı (pid=%d, url=%s)", viewerPID, targetURL)

	go func() {
		_ = cmd.Wait()
	}()
}

func setBroadcastViewer(active bool, targetURL string) {
	viewerMu.Lock()
	defer viewerMu.Unlock()

	if !active {
		if viewerStopCh != nil {
			close(viewerStopCh)
			viewerStopCh = nil
		}
		pid := viewerPID
		viewerActive = false
		viewerPID = 0
		viewerURL = ""

		closeKioskWindowsInstant()

		if pid > 0 {
			cmd := exec.Command("taskkill.exe", "/F", "/T", "/PID", strconv.Itoa(pid))
			cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
			_ = cmd.Run()
		}

		ps := `Get-CimInstance Win32_Process -ErrorAction SilentlyContinue | Where-Object { $_.CommandLine -and $_.CommandLine -like '*lancast-viewer-profile*' } | ForEach-Object { Stop-Process -Id $_.ProcessId -Force -ErrorAction SilentlyContinue }`
		_, _ = runHiddenPowerShell(ps)
		log.Println("[Viewer] Tam ekran yayın penceresi kapatıldı, masaüstüne dönüldü")
		return
	}

	viewerURL = targetURL
	if viewerActive {
		if !raiseViewerOnce() {
			launchKioskProcessLocked(targetURL)
		}
		return
	}

	viewerActive = true
	launchKioskProcessLocked(targetURL)
	viewerStopCh = make(chan struct{})
	startTopmostEnforcer(viewerStopCh)
}
