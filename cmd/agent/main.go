package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
	"lancast/sfu"
)

var agentVersion = "1.3.2"

type serverCommand struct {
	Type        string           `json:"type"`
	ID          string           `json:"id,omitempty"`
	Monitoring  *bool            `json:"monitoring,omitempty"`
	Remote      *bool            `json:"remote,omitempty"`
	Input       *sfu.RemoteInput `json:"input,omitempty"`
	Action      string           `json:"action,omitempty"`
	Active      bool             `json:"active,omitempty"`
	Mode        string           `json:"mode,omitempty"`
	Muted       bool             `json:"muted,omitempty"`
	Blocked     bool             `json:"blocked,omitempty"`
	Locked      bool             `json:"locked,omitempty"`
	BlackScreen bool             `json:"blackScreen,omitempty"`
	Message     string           `json:"message,omitempty"`
	URL         string           `json:"url,omitempty"`
	OpenURL     bool             `json:"openUrl,omitempty"`
	FileID      string           `json:"fileId,omitempty"`
	FileName    string           `json:"fileName,omitempty"`
	Subfolder   string           `json:"subfolder,omitempty"`
	UpdateID    string           `json:"updateId,omitempty"`
	RunID       string           `json:"runId,omitempty"`
	SHA256      string           `json:"sha256,omitempty"`
	Size        int64            `json:"size,omitempty"`
}

type agentConn struct {
	conn   *websocket.Conn
	sendMu sync.Mutex
}

func (a *agentConn) sendJSON(v any) error {
	a.sendMu.Lock()
	defer a.sendMu.Unlock()
	_ = a.conn.SetWriteDeadline(time.Now().Add(8 * time.Second))
	return a.conn.WriteJSON(v)
}

func main() {
	defaultName, _ := os.Hostname()
	if defaultName == "" {
		defaultName = "PC"
	}
	defaultPIN := os.Getenv("LANCAST_PIN")
	if defaultPIN == "" {
		defaultPIN = "1234"
	}

	serverURL := flag.String("server", "", "Öğretmen sunucu adresi (boş bırakılırsa yerel ağda otomatik aranır)")
	pin := flag.String("pin", defaultPIN, "Öğretmen sunucu güvenlik PIN/şifresi")
	name := flag.String("name", defaultName, "Öğrenci bilgisayar/masa adı")
	discoveryPort := flag.Int("discovery-port", 8081, "Otomatik sunucu keşif UDP portu")
	thumbIntervalMs := flag.Int("thumb-ms", 1500, "İzleme duvarı yenileme aralığı (ms)")
	remoteFPS := flag.Int("remote-fps", 12, "Uzaktan bağlantı kare hızı (FPS)")
	noInstall := flag.Bool("no-install", false, "Otomatik kurulum ve başlangıç kaydı yapmadan tek seferlik çalıştır")
	uninstall := flag.Bool("uninstall", false, "Kurulu öğrenci ajanını ve otomatik başlatma kaydını kaldır")
	flag.Parse()

	if *uninstall {
		runUninstall()
		return
	}

	explicitFlags := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		explicitFlags[f.Name] = true
	})

	cfg := agentConfig{
		Server:        strings.TrimSpace(*serverURL),
		PIN:           strings.TrimSpace(*pin),
		Name:          strings.TrimSpace(*name),
		DiscoveryPort: *discoveryPort,
		ThumbMs:       *thumbIntervalMs,
		RemoteFPS:     *remoteFPS,
	}

	// One-click self-installer: copies to permanent folder, registers OS autostart, launches installed copy
	if handedOff, resolvedCfg := ensureInstalledAndAutoStart(cfg, explicitFlags, *noInstall); handedOff {
		return
	} else {
		cfg = resolvedCfg
	}

	// Clean up any leftover .old backup from a prior Windows OTA update
	cleanupOldUpdateBinary()

	// Prevent duplicate agent instances on the same student computer
	if !acquireSingleInstance() {
		log.Println("[LANcast Agent] Bu bilgisayarda zaten çalışan bir LANcast ajanı var.")
		return
	}

	if cfg.Name == "" {
		cfg.Name = defaultName
	}
	if cfg.PIN == "" {
		cfg.PIN = defaultPIN
	}
	if cfg.DiscoveryPort <= 0 {
		cfg.DiscoveryPort = 8081
	}
	if cfg.ThumbMs < 500 {
		cfg.ThumbMs = 500
	}
	if cfg.RemoteFPS < 2 {
		cfg.RemoteFPS = 2
	}
	if cfg.RemoteFPS > 20 {
		cfg.RemoteFPS = 20
	}

	// Fail-safe: always close kiosk viewer, unlock student keyboard/mouse, volume keys, and close black lock screen on exit
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-sigCh
		setBroadcastViewer(false, "")
		setLockScreenVisible(false)
		setInputLocked(false)
		setVolumeKeysBlocked(false)
		os.Exit(0)
	}()
	defer func() {
		setBroadcastViewer(false, "")
		setLockScreenVisible(false)
		setInputLocked(false)
		setVolumeKeysBlocked(false)
	}()

	log.Printf("[LANcast Agent] Başlatılıyor: ad=%q os=%s/%s", cfg.Name, runtime.GOOS, runtime.GOARCH)

	lastKnownServer := strings.TrimSpace(cfg.LastServer)
	backoff := 2 * time.Second

	for {
		target := strings.TrimSpace(cfg.Server)
		if target == "" {
			log.Printf("[Discovery] Yerel ağda öğretmen sunucusu aranıyor (UDP :%d)...", cfg.DiscoveryPort)
			discovered, err := discoverServer(cfg.DiscoveryPort, 2500*time.Millisecond)
			if err == nil && discovered != "" {
				target = discovered
				log.Printf("[Discovery] Öğretmen sunucusu bulundu: %s", target)
			} else if lastKnownServer != "" {
				log.Printf("[Discovery] UDP yanıtı alınamadı, bilinen son sunucu deneniyor: %s", lastKnownServer)
				target = lastKnownServer
			} else {
				log.Printf("[Discovery] Sunucu bulunamadı, %v sonra tekrar denenecek...", backoff)
				time.Sleep(backoff)
				if backoff < 4*time.Second {
					backoff += 500 * time.Millisecond
				}
				continue
			}
		}

		baseHTTP, wsURL, err := buildAgentURLs(target, cfg.Name, cfg.PIN)
		if err != nil {
			log.Printf("[LANcast Agent] Geçersiz sunucu adresi (%s): %v", target, err)
			time.Sleep(3 * time.Second)
			continue
		}

		connectedDuration := runAgentSession(baseHTTP, wsURL, cfg.PIN, time.Duration(cfg.ThumbMs)*time.Millisecond, cfg.RemoteFPS, func() {
			if lastKnownServer != baseHTTP {
				lastKnownServer = baseHTTP
				cfg.LastServer = baseHTTP
				if _, _, cfgPath, pErr := getInstallPaths(); pErr == nil && !*noInstall {
					_ = saveConfigFile(cfgPath, cfg)
				}
			}
		})
		// Safety guarantee: never leave student locked, black-screened, or stuck in kiosk viewer on disconnect
		setBroadcastViewer(false, "")
		setLockScreenVisible(false)
		setInputLocked(false)
		setVolumeKeysBlocked(false)

		if connectedDuration > 10*time.Second {
			backoff = 2 * time.Second
		} else if backoff < 4*time.Second {
			backoff += 500 * time.Millisecond
		}
		log.Printf("[LANcast Agent] Bağlantı kesildi, %v sonra yeniden bağlanılacak...", backoff)
		time.Sleep(backoff)
	}
}

func runAgentSession(baseHTTP, wsURL, pin string, thumbInterval time.Duration, remoteFPS int, onConnected func()) time.Duration {
	dialer := websocket.Dialer{
		HandshakeTimeout: 4 * time.Second,
	}
	conn, resp, err := dialer.Dial(wsURL, nil)
	if err != nil {
		if resp != nil && resp.StatusCode == 401 {
			log.Printf("[LANcast Agent] Kimlik doğrulama reddedildi (401): -pin değerini kontrol edin!")
		} else {
			log.Printf("[LANcast Agent] Sunucuya bağlanılamadı (%s): %v", baseHTTP, err)
		}
		return 0
	}
	defer conn.Close()

	startedAt := time.Now()
	log.Printf("[LANcast Agent] Sunucuya bağlandı: %s", baseHTTP)
	if onConnected != nil {
		onConnected()
	}

	ac := &agentConn{conn: conn}
	conn.SetReadLimit(2 * 1024 * 1024)
	_ = conn.SetReadDeadline(time.Now().Add(22 * time.Second))
	conn.SetPingHandler(func(appData string) error {
		_ = conn.SetReadDeadline(time.Now().Add(22 * time.Second))
		ac.sendMu.Lock()
		defer ac.sendMu.Unlock()
		return conn.WriteControl(websocket.PongMessage, []byte(appData), time.Now().Add(5*time.Second))
	})
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(22 * time.Second))
		return nil
	})

	var monitoringOn atomic.Bool
	var remoteOn atomic.Bool
	var audioMode atomic.Value
	audioMode.Store(sfu.AudioModeFree)

	stopCh := make(chan struct{})
	defer close(stopCh)
	triggerFrame := make(chan struct{}, 1)

	// Client-side WebSocket heartbeat so abrupt teacher PC power-off is detected within seconds
	go func() {
		ticker := time.NewTicker(8 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				ac.sendMu.Lock()
				pingErr := conn.WriteControl(websocket.PingMessage, nil, time.Now().Add(5*time.Second))
				ac.sendMu.Unlock()
				if pingErr != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()

	// Send initial screen dimensions
	if w, h := getPrimaryScreenSize(); w > 0 && h > 0 {
		_ = ac.sendJSON(map[string]any{
			"type":         "agent_status",
			"screenWidth":  w,
			"screenHeight": h,
		})
	}

	// Audio policy enforcement watchdog:
	// On Windows, runPersistentAudioGuard handles 0ms COM IAudioEndpointVolumeCallback + taskbar speaker click lock;
	// on Linux, poll every 500ms via wpctl/pactl/amixer.
	if runtime.GOOS != "windows" {
		go func() {
			ticker := time.NewTicker(500 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stopCh:
					return
				case <-ticker.C:
					mode, _ := audioMode.Load().(string)
					switch mode {
					case sfu.AudioModeLockedMute:
						_ = enforceLockedAudioMute()
					case sfu.AudioModeLockedUnmute:
						if muted, err := getSystemAudioMute(); err == nil && muted {
							_ = restoreAudioUnmuted()
						}
					}
				}
			}
		}()
	}

	// Screen capture loop (zero CPU when neither monitoring nor remote control is active)
	go func() {
		remoteInterval := time.Second / time.Duration(remoteFPS)
		for {
			isRemote := remoteOn.Load()
			isMon := monitoringOn.Load()

			if !isRemote && !isMon {
				select {
				case <-stopCh:
					return
				case <-triggerFrame:
					continue
				case <-time.After(500 * time.Millisecond):
					continue
				}
			}

			var mode string
			var maxWidth, quality int
			var wait time.Duration

			if isRemote {
				mode = "remote"
				maxWidth = 0 // Native full resolution (no downscaling) for razor-sharp readable text
				quality = 90
				wait = remoteInterval
			} else {
				mode = "thumb"
				maxWidth = 540
				quality = 65
				wait = thumbInterval
			}

			t0 := time.Now()
			b64, sw, sh, capErr := captureScreenJPEG(maxWidth, quality)
			if capErr == nil && b64 != "" {
				if err := ac.sendJSON(map[string]any{
					"type":   "frame",
					"mode":   mode,
					"data":   b64,
					"width":  sw,
					"height": sh,
				}); err != nil {
					return
				}
			}

			elapsed := time.Since(t0)
			sleepDur := wait - elapsed
			if sleepDur < 30*time.Millisecond {
				sleepDur = 30 * time.Millisecond
			}
			select {
			case <-stopCh:
				return
			case <-triggerFrame:
			case <-time.After(sleepDur):
			}
		}
	}()

	for {
		_, raw, err := conn.ReadMessage()
		if err != nil {
			return time.Since(startedAt)
		}
		_ = conn.SetReadDeadline(time.Now().Add(22 * time.Second))

		var cmd serverCommand
		if err := json.Unmarshal(raw, &cmd); err != nil {
			continue
		}

		switch cmd.Type {
		case "config":
			changed := false
			if cmd.Monitoring != nil {
				monitoringOn.Store(*cmd.Monitoring)
				changed = true
			}
			if cmd.Remote != nil {
				remoteOn.Store(*cmd.Remote)
				changed = true
			}
			if changed {
				select {
				case triggerFrame <- struct{}{}:
				default:
				}
			}

		case "input":
			if cmd.Input != nil {
				go handleRemoteInput(*cmd.Input)
			}

		case "input_lock":
			locked := cmd.Locked
			showBlack := locked && cmd.BlackScreen
			go func() {
				setLockScreenVisible(showBlack)
				if err := setInputLocked(locked); err != nil {
					setLockScreenVisible(false)
					_ = ac.sendJSON(map[string]any{
						"type":        "agent_status",
						"inputLocked": false,
						"error":       "Klavye/fare kilidi hatası: " + err.Error(),
					})
					return
				}
				_ = ac.sendJSON(map[string]any{
					"type":        "agent_status",
					"inputLocked": locked,
				})
			}()

		case "power":
			go func(action string) {
				if err := executePowerAction(action); err != nil {
					_ = ac.sendJSON(map[string]any{
						"type":  "agent_status",
						"error": "Güç komutu hatası: " + err.Error(),
					})
					return
				}
				label := "Kapatma komutu uygulandı (5 sn)"
				if action == "restart" {
					label = "Yeniden başlatma komutu uygulandı (5 sn)"
				}
				_ = ac.sendJSON(map[string]any{
					"type": "agent_status",
					"note": label,
				})
			}(cmd.Action)

		case "deepfreeze":
			go func(runID, action string) {
				note, err := executeDeepFreezeAction(action)
				if err != nil {
					_ = ac.sendJSON(map[string]any{
						"type":  "deepfreeze_result",
						"runId": runID,
						"ok":    false,
						"error": err.Error(),
					})
					return
				}
				_ = ac.sendJSON(map[string]any{
					"type":  "deepfreeze_result",
					"runId": runID,
					"ok":    true,
					"note":  note,
				})
			}(cmd.RunID, cmd.Action)

		case "audio":
			mode := cmd.Mode
			if mode == "" {
				if cmd.Muted {
					mode = sfu.AudioModeLockedMute
				} else {
					mode = sfu.AudioModeFree
				}
			}
			audioMode.Store(mode)
			go func(m string) {
				var err error
				var note string
				switch m {
				case sfu.AudioModeLockedMute:
					setAudioLockMode(m)
					err = enforceLockedAudioMute()
					note = "Ses kısıldı ve kilitlendi (klavye + görev çubuğu ses ikonu engellendi)"
				case sfu.AudioModeLockedUnmute:
					setAudioLockMode(m)
					err = restoreAudioUnmuted()
					note = "Ses açıldı ve kilitlendi (klavye + görev çubuğu ses ikonu engellendi)"
				default:
					setAudioLockMode(sfu.AudioModeFree)
					_ = restoreAudioUnmuted()
					note = "Ses öğrenci kullanımına bırakıldı"
				}
				if err != nil {
					_ = ac.sendJSON(map[string]any{
						"type":  "agent_status",
						"error": "Ses ayarı hatası: " + err.Error(),
					})
					return
				}
				_ = ac.sendJSON(map[string]any{
					"type":      "agent_status",
					"audioMode": m,
					"note":      note,
				})
			}(mode)

		case "camera":
			go func(blocked bool) {
				note, err := setCameraBlocked(blocked)
				if err != nil {
					_ = ac.sendJSON(map[string]any{
						"type":  "agent_status",
						"error": "Kamera ayarı hatası: " + err.Error(),
					})
					return
				}
				_ = ac.sendJSON(map[string]any{
					"type": "agent_status",
					"note": note,
				})
			}(cmd.Blocked)

		case "download_file":
			go func(fileID, fileName, subfolder string) {
				savedPath, dlErr := downloadFileToDesktop(baseHTTP, pin, fileID, fileName, subfolder)
				if dlErr != nil {
					_ = ac.sendJSON(map[string]any{
						"type":     "file_result",
						"fileId":   fileID,
						"fileName": fileName,
						"ok":       false,
						"error":    dlErr.Error(),
					})
					return
				}
				_ = ac.sendJSON(map[string]any{
					"type":      "file_result",
					"fileId":    fileID,
					"fileName":  fileName,
					"savedPath": savedPath,
					"ok":        true,
				})
			}(cmd.FileID, cmd.FileName, cmd.Subfolder)

		case "self_update":
			if cmd.UpdateID != "" {
				go performSelfUpdate(ac, baseHTTP, pin, cmd.UpdateID, cmd.SHA256)
			}

		case "message":
			go func(text, link string, openLink bool) {
				if openLink && link != "" {
					_ = openURLInBrowser(link)
				}
				if text != "" || (link != "" && !openLink) {
					showDesktopMessage("Öğretmen Mesajı", text, link)
				}
			}(cmd.Message, cmd.URL, cmd.OpenURL)

		case "broadcast_viewer":
			go setBroadcastViewer(cmd.Active, cmd.URL)

		case "open_url":
			if cmd.URL != "" {
				go func(link string) {
					if err := openURLInBrowser(link); err != nil {
						_ = ac.sendJSON(map[string]any{
							"type":  "agent_status",
							"error": "Bağlantı açılamadı: " + err.Error(),
						})
					}
				}(cmd.URL)
			}
		}
	}
}

func downloadFileToDesktop(baseHTTP, pin, fileID, fileName, subfolder string) (string, error) {
	desktopDir, err := getDesktopDir()
	if err != nil {
		return "", fmt.Errorf("masaüstü klasörü bulunamadı: %w", err)
	}

	targetDir := desktopDir
	if subfolder != "" {
		cleanSub := filepath.Base(strings.ReplaceAll(subfolder, "\\", "/"))
		if cleanSub != "" && cleanSub != "." && cleanSub != ".." {
			targetDir = filepath.Join(desktopDir, cleanSub)
		}
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", err
	}

	cleanName := filepath.Base(strings.ReplaceAll(fileName, "\\", "/"))
	if cleanName == "" || cleanName == "." || cleanName == ".." {
		return "", fmt.Errorf("geçersiz dosya adı")
	}

	downloadURL := fmt.Sprintf("%s/api/files/%s?pin=%s", strings.TrimRight(baseHTTP, "/"), url.PathEscape(fileID), url.QueryEscape(pin))
	client := &http.Client{Timeout: 5 * time.Minute}
	resp, err := client.Get(downloadURL)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("sunucu HTTP %d döndürdü", resp.StatusCode)
	}

	finalPath := filepath.Join(targetDir, cleanName)
	tmpPath := finalPath + ".lancast.part"
	out, err := os.Create(tmpPath)
	if err != nil {
		return "", err
	}
	if _, err := io.Copy(out, resp.Body); err != nil {
		_ = out.Close()
		_ = os.Remove(tmpPath)
		return "", err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}

	// Replace existing file cleanly on Windows & Linux
	_ = os.Remove(finalPath)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return "", err
	}
	return finalPath, nil
}

func buildAgentURLs(serverHTTP, name, pin string) (string, string, error) {
	raw := strings.TrimSpace(serverHTTP)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", "", err
	}
	baseHTTP := fmt.Sprintf("%s://%s", u.Scheme, u.Host)

	wsU := *u
	switch wsU.Scheme {
	case "https", "wss":
		wsU.Scheme = "wss"
	default:
		wsU.Scheme = "ws"
	}
	wsU.Path = "/ws"
	q := wsU.Query()
	q.Set("role", "agent")
	q.Set("name", name)
	q.Set("pin", pin)
	q.Set("os", runtime.GOOS)
	q.Set("arch", runtime.GOARCH)
	q.Set("ver", agentVersion)
	wsU.RawQuery = q.Encode()
	return baseHTTP, wsU.String(), nil
}

func collectBroadcastIPs() []net.IP {
	seen := make(map[string]bool)
	var ips []net.IP

	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				ipNet, ok := addr.(*net.IPNet)
				if !ok || ipNet.IP == nil {
					continue
				}
				ip4 := ipNet.IP.To4()
				if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() || len(ipNet.Mask) != 4 {
					continue
				}
				bcast := make(net.IP, 4)
				for i := 0; i < 4; i++ {
					bcast[i] = ip4[i] | ^ipNet.Mask[i]
				}
				key := bcast.String()
				if !seen[key] {
					seen[key] = true
					ips = append(ips, bcast)
				}
			}
		}
	}
	if !seen["255.255.255.255"] {
		ips = append(ips, net.IPv4bcast)
	}
	return ips
}

func discoverServer(discoveryPort int, timeout time.Duration) (string, error) {
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4zero, Port: 0})
	if err != nil {
		return "", err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(timeout))
	payload := []byte("LANCAST_DISCOVER")
	for _, bcastIP := range collectBroadcastIPs() {
		_, _ = conn.WriteToUDP(payload, &net.UDPAddr{IP: bcastIP, Port: discoveryPort})
	}

	buf := make([]byte, 256)
	n, remoteAddr, err := conn.ReadFromUDP(buf)
	if err != nil {
		return "", err
	}
	reply := strings.TrimSpace(string(buf[:n]))
	if !strings.HasPrefix(reply, "LANCAST_SERVER:") {
		return "", fmt.Errorf("unexpected discovery reply: %q", reply)
	}
	httpPort := strings.TrimPrefix(reply, "LANCAST_SERVER:")
	return fmt.Sprintf("http://%s:%s", remoteAddr.IP.String(), httpPort), nil
}
