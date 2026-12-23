//go:build linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"lancast/sfu"
)

var (
	linuxInputMu       sync.Mutex
	disabledInputDevs  []string
	xinputIDLineRegexp = regexp.MustCompile(`id=(\d+)`)
)

func setInputLocked(locked bool) error {
	linuxInputMu.Lock()
	defer linuxInputMu.Unlock()

	xinput, err := exec.LookPath("xinput")
	if err != nil {
		if locked {
			return errors.New("xinput bulunamadı (sudo apt install xinput)")
		}
		return nil
	}

	if !locked {
		for _, id := range disabledInputDevs {
			_ = exec.Command(xinput, "enable", id).Run()
		}
		disabledInputDevs = nil
		return nil
	}

	if len(disabledInputDevs) > 0 {
		return nil
	}

	out, err := exec.Command(xinput, "list").Output()
	if err != nil {
		return err
	}
	var ids []string
	for _, line := range strings.Split(string(out), "\n") {
		lower := strings.ToLower(line)
		// Only disable physical slave pointer/keyboard devices (never Virtual core / XTEST)
		if !strings.Contains(lower, "slave") || strings.Contains(lower, "xtest") || strings.Contains(lower, "virtual core") || strings.Contains(lower, "power button") {
			continue
		}
		if m := xinputIDLineRegexp.FindStringSubmatch(line); len(m) == 2 {
			ids = append(ids, m[1])
		}
	}

	for _, id := range ids {
		if err := exec.Command(xinput, "disable", id).Run(); err == nil {
			disabledInputDevs = append(disabledInputDevs, id)
		}
	}
	return nil
}

func getDesktopDir() (string, error) {
	if out, err := exec.Command("xdg-user-dir", "DESKTOP").Output(); err == nil {
		p := strings.TrimSpace(string(out))
		if p != "" {
			return p, nil
		}
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	for _, cand := range []string{"Masaüstü", "Desktop"} {
		p := filepath.Join(home, cand)
		if st, statErr := os.Stat(p); statErr == nil && st.IsDir() {
			return p, nil
		}
	}
	return filepath.Join(home, "Desktop"), nil
}

func getSystemAudioMute() (bool, error) {
	if _, err := exec.LookPath("wpctl"); err == nil {
		if out, runErr := exec.Command("wpctl", "get-volume", "@DEFAULT_AUDIO_SINK@").Output(); runErr == nil {
			return strings.Contains(string(out), "[MUTED]"), nil
		}
	}
	if _, err := exec.LookPath("pactl"); err == nil {
		if out, runErr := exec.Command("pactl", "get-sink-mute", "@DEFAULT_SINK@").Output(); runErr == nil {
			return strings.Contains(strings.ToLower(string(out)), "yes"), nil
		}
	}
	if _, err := exec.LookPath("amixer"); err == nil {
		if out, runErr := exec.Command("amixer", "get", "Master").Output(); runErr == nil {
			return strings.Contains(string(out), "[off]"), nil
		}
	}
	return false, errors.New("ses durumu okunamadı")
}

func captureScreenFallback() (image.Image, error) {
	if grimPath, err := exec.LookPath("grim"); err == nil {
		out, runErr := exec.Command(grimPath, "-").Output()
		if runErr == nil {
			return png.Decode(bytes.NewReader(out))
		}
	}
	return nil, errors.New("Linux ekran yakalama başarısız")
}

func handleRemoteInput(ev sfu.RemoteInput) {
	xdotool, err := exec.LookPath("xdotool")
	if err != nil {
		return
	}
	w, h := getPrimaryScreenSize()
	if w <= 0 || h <= 0 {
		w, h = 1920, 1080
	}

	clamp := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}

	px := strconv.Itoa(int(clamp(ev.X) * float64(w)))
	py := strconv.Itoa(int(clamp(ev.Y) * float64(h)))

	btnNum := "1"
	switch ev.Button {
	case "middle":
		btnNum = "2"
	case "right":
		btnNum = "3"
	}

	switch ev.Kind {
	case "move":
		_ = exec.Command(xdotool, "mousemove", "--sync", px, py).Run()
	case "mousedown":
		_ = exec.Command(xdotool, "mousemove", "--sync", px, py, "mousedown", btnNum).Run()
	case "mouseup":
		_ = exec.Command(xdotool, "mousemove", "--sync", px, py, "mouseup", btnNum).Run()
	case "wheel":
		if ev.DeltaY > 0 {
			_ = exec.Command(xdotool, "click", "5").Run()
		} else if ev.DeltaY < 0 {
			_ = exec.Command(xdotool, "click", "4").Run()
		}
	case "keydown":
		runes := []rune(ev.Key)
		if len(runes) == 1 && !ev.Ctrl && !ev.Alt && !ev.Meta && ev.Key != " " {
			_ = exec.Command(xdotool, "type", "--clearmodifiers", "--delay", "1", ev.Key).Run()
			return
		}
		xkey := mapDOMKeyToX11(ev.Key)
		if xkey != "" {
			if ev.Ctrl {
				xkey = "ctrl+" + xkey
			}
			if ev.Alt {
				xkey = "alt+" + xkey
			}
			if ev.Shift && len(runes) != 1 {
				xkey = "shift+" + xkey
			}
			_ = exec.Command(xdotool, "key", xkey).Run()
		}
	}
}

func mapDOMKeyToX11(key string) string {
	switch key {
	case "Enter":
		return "Return"
	case "Backspace":
		return "BackSpace"
	case "Tab":
		return "Tab"
	case "Escape":
		return "Escape"
	case " ":
		return "space"
	case "ArrowUp":
		return "Up"
	case "ArrowDown":
		return "Down"
	case "ArrowLeft":
		return "Left"
	case "ArrowRight":
		return "Right"
	case "Delete":
		return "Delete"
	case "Home":
		return "Home"
	case "End":
		return "End"
	case "PageUp":
		return "Page_Up"
	case "PageDown":
		return "Page_Down"
	case "Insert":
		return "Insert"
	case "F1", "F2", "F3", "F4", "F5", "F6", "F7", "F8", "F9", "F10", "F11", "F12":
		return key
	default:
		if len(key) == 1 {
			return strings.ToLower(key)
		}
		return ""
	}
}

func executePowerAction(action string) error {
	switch action {
	case "shutdown":
		if err := exec.Command("systemctl", "poweroff").Run(); err == nil {
			return nil
		}
		if err := exec.Command("sudo", "-n", "shutdown", "-h", "now").Run(); err == nil {
			return nil
		}
		return exec.Command("shutdown", "-h", "now").Run()
	case "restart":
		if err := exec.Command("systemctl", "reboot").Run(); err == nil {
			return nil
		}
		if err := exec.Command("sudo", "-n", "shutdown", "-r", "now").Run(); err == nil {
			return nil
		}
		return exec.Command("shutdown", "-r", "now").Run()
	default:
		return errors.New("geçersiz güç komutu")
	}
}

func setVolumeKeysBlocked(_ bool) {
	// On Linux, hardware volume keys are handled by desktop media daemons and countered
	// immediately by enforceLockedAudioMute (mute + 0% volume).
}

func enforceLockedAudioMute() error {
	if _, err := exec.LookPath("wpctl"); err == nil {
		_ = exec.Command("wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", "0%").Run()
		if runErr := exec.Command("wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", "1").Run(); runErr == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("pactl"); err == nil {
		_ = exec.Command("pactl", "set-sink-volume", "@DEFAULT_SINK@", "0%").Run()
		if runErr := exec.Command("pactl", "set-sink-mute", "@DEFAULT_SINK@", "1").Run(); runErr == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("amixer"); err == nil {
		if runErr := exec.Command("amixer", "set", "Master", "0%", "mute").Run(); runErr == nil {
			return nil
		}
	}
	return setSystemAudioMute(true)
}

func restoreAudioUnmuted() error {
	if _, err := exec.LookPath("wpctl"); err == nil {
		_ = exec.Command("wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", "0").Run()
		_ = exec.Command("wpctl", "set-volume", "@DEFAULT_AUDIO_SINK@", "50%").Run()
		return nil
	}
	if _, err := exec.LookPath("pactl"); err == nil {
		_ = exec.Command("pactl", "set-sink-mute", "@DEFAULT_SINK@", "0").Run()
		_ = exec.Command("pactl", "set-sink-volume", "@DEFAULT_SINK@", "50%").Run()
		return nil
	}
	if _, err := exec.LookPath("amixer"); err == nil {
		_ = exec.Command("amixer", "set", "Master", "50%", "unmute").Run()
		return nil
	}
	return setSystemAudioMute(false)
}

func setSystemAudioMute(muted bool) error {
	if _, err := exec.LookPath("wpctl"); err == nil {
		val := "0"
		if muted {
			val = "1"
		}
		if runErr := exec.Command("wpctl", "set-mute", "@DEFAULT_AUDIO_SINK@", val).Run(); runErr == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("pactl"); err == nil {
		val := "0"
		if muted {
			val = "1"
		}
		if runErr := exec.Command("pactl", "set-sink-mute", "@DEFAULT_SINK@", val).Run(); runErr == nil {
			return nil
		}
	}
	if _, err := exec.LookPath("amixer"); err == nil {
		val := "unmute"
		if muted {
			val = "mute"
		}
		if runErr := exec.Command("amixer", "set", "Master", val).Run(); runErr == nil {
			return nil
		}
	}
	return errors.New("wpctl, pactl veya amixer bulunamadı")
}

func setCameraBlocked(blocked bool) (string, error) {
	devices, _ := filepath.Glob("/dev/video*")
	if len(devices) == 0 {
		if blocked {
			return "Kamera aygıtı bulunamadı (/dev/video*)", nil
		}
		return "Kamera izni açık (aygıt yok)", nil
	}

	mode := "660"
	if blocked {
		mode = "000"
	}

	isRoot := os.Geteuid() == 0
	var lastErr error
	for _, dev := range devices {
		var cmd *exec.Cmd
		if isRoot {
			cmd = exec.Command("chmod", mode, dev)
		} else {
			cmd = exec.Command("sudo", "-n", "chmod", mode, dev)
		}
		if err := cmd.Run(); err != nil {
			lastErr = err
		}
	}

	if lastErr != nil {
		return "", fmt.Errorf("kamera aygıtı için root/sudo izni gerekli: %v", lastErr)
	}
	if blocked {
		return "Kamera aygıtları engellendi", nil
	}
	return "Kamera aygıtlarına izin verildi", nil
}

func openURLInBrowser(rawURL string) error {
	if _, err := exec.LookPath("xdg-open"); err == nil {
		return exec.Command("xdg-open", rawURL).Start()
	}
	return errors.New("xdg-open bulunamadı")
}

func executeDeepFreezeAction(action string) (string, error) {
	return "", errors.New("Deep Freeze komutu yalnızca Windows bilgisayarlarda desteklenir")
}

func setAudioLockMode(mode string) {
	// Linux enforces audio policy via the 500ms wpctl/pactl/amixer watchdog loop in main.go.
}
