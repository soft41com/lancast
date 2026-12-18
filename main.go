package main

import (
	"context"
	"embed"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"lancast/sfu"
)

//go:embed web/*
var embeddedWeb embed.FS

func main() {
	defaultPIN := os.Getenv("LANCAST_PIN")
	if defaultPIN == "" {
		defaultPIN = "1234"
	}

	port := flag.Int("port", 8090, "HTTP ve WebSocket sunucu portu")
	udpMin := flag.Uint("udp-min", 50000, "WebRTC UDP başlangıç portu")
	udpMax := flag.Uint("udp-max", 50100, "WebRTC UDP bitiş portu")
	discoveryPort := flag.Int("discovery-port", 8081, "Öğrenci ajanı LAN otomatik keşif UDP portu (0=kapalı)")
	pin := flag.String("pin", defaultPIN, "Öğretmen paneli ve ajan güvenlik PIN/şifresi")
	noInstall := flag.Bool("no-install", false, "Otomatik kurulum ve başlangıç kaydı yapmadan tek seferlik çalıştır")
	uninstall := flag.Bool("uninstall", false, "Kurulu öğretmen sunucusunu ve otomatik başlatma kaydını kaldır")
	flag.Parse()

	if *uninstall {
		runServerUninstall()
		return
	}

	explicitFlags := make(map[string]bool)
	flag.Visit(func(f *flag.Flag) {
		explicitFlags[f.Name] = true
	})

	cfg := serverConfig{
		Port:          *port,
		UDPMin:        *udpMin,
		UDPMax:        *udpMax,
		DiscoveryPort: *discoveryPort,
		PIN:           *pin,
	}

	// One-click self-install: copies to permanent folder, registers autostart on boot,
	// creates Desktop shortcut, starts background server, and opens Teacher Panel.
	handedOff, resolvedCfg, logPath, configPath := ensureServerInstalledAndAutoStart(cfg, explicitFlags, *noInstall)
	if handedOff {
		return
	}
	cfg = resolvedCfg

	// If server is already running, just open the Teacher Panel in the browser cleanly
	if !*noInstall && !acquireServerSingleInstance() {
		_ = openTeacherPanelInBrowser(fmt.Sprintf("http://localhost:%d/teacher", cfg.Port))
		return
	}

	if logPath != "" {
		if lf, lfErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644); lfErr == nil {
			defer lf.Close()
			log.SetOutput(io.MultiWriter(os.Stderr, lf))
		}
	}

	if cfg.UDPMin > 65535 || cfg.UDPMax > 65535 || cfg.UDPMin > cfg.UDPMax {
		log.Fatalf("Geçersiz UDP port aralığı: %d-%d", cfg.UDPMin, cfg.UDPMax)
	}

	hub, err := sfu.NewHub(cfg.Port, uint16(cfg.UDPMin), uint16(cfg.UDPMax), cfg.PIN)
	if err != nil {
		log.Fatalf("SFU başlatılamadı: %v", err)
	}
	hub.SetRequireTeacherPin(cfg.RequireTeacherPin)
	defer hub.CleanupFiles()

	hub.StartDiscoveryResponder(cfg.DiscoveryPort)

	webRoot, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		log.Fatalf("Gömülü web dosyaları yüklenemedi: %v", err)
	}

	serveEmbeddedFile := func(filename, contentType string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			data, readErr := fs.ReadFile(webRoot, filename)
			if readErr != nil {
				http.Error(w, "Dosya bulunamadı", http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", contentType)
			w.Header().Set("Cache-Control", "no-cache")
			_, _ = w.Write(data)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/ws", hub.ServeWS)

	// Authentication endpoints for Teacher Panel
	mux.HandleFunc("/api/auth", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"authenticated":     hub.IsTeacherAuthenticated(r),
			"requireTeacherPin": hub.RequireTeacherPin(),
			"isLocalhost":       sfu.IsLoopbackRequest(r),
		})
	})

	// Application Settings endpoint (persists to config.json across reboots)
	mux.HandleFunc("/api/settings", func(w http.ResponseWriter, r *http.Request) {
		if !hub.IsTeacherAuthenticated(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")

		if r.Method == http.MethodGet {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"requireTeacherPin": hub.RequireTeacherPin(),
				"port":              cfg.Port,
				"udpMin":            cfg.UDPMin,
				"udpMax":            cfg.UDPMax,
				"discoveryPort":     cfg.DiscoveryPort,
			})
			return
		}

		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}

		var req struct {
			RequireTeacherPin *bool  `json:"requireTeacherPin"`
			NewPIN            string `json:"newPin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "geçersiz istek", http.StatusBadRequest)
			return
		}

		if req.RequireTeacherPin != nil {
			cfg.RequireTeacherPin = *req.RequireTeacherPin
			hub.SetRequireTeacherPin(cfg.RequireTeacherPin)
			// Ensure the teacher's current browser session gets a cookie when turning PIN ON
			// so they aren't abruptly locked out mid-session.
			if cfg.RequireTeacherPin {
				if cookie, err := r.Cookie(sfu.SessionCookieName); err != nil || cookie.Value == "" {
					token := hub.CreateSession()
					http.SetCookie(w, &http.Cookie{
						Name:     sfu.SessionCookieName,
						Value:    token,
						Path:     "/",
						HttpOnly: true,
						SameSite: http.SameSiteLaxMode,
						MaxAge:   86400,
					})
				}
			}
		}

		if trimmedPin := strings.TrimSpace(req.NewPIN); trimmedPin != "" {
			if len(trimmedPin) < 4 {
				w.WriteHeader(http.StatusBadRequest)
				_ = json.NewEncoder(w).Encode(map[string]any{
					"ok":    false,
					"error": "PIN / şifre en az 4 karakter olmalıdır",
				})
				return
			}
			cfg.PIN = trimmedPin
			hub.SetPIN(trimmedPin)
		}

		if configPath != "" {
			_ = saveServerConfig(configPath, cfg)
		}

		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":                true,
			"requireTeacherPin": hub.RequireTeacherPin(),
		})
	})

	mux.HandleFunc("/api/login", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			PIN string `json:"pin"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "geçersiz istek", http.StatusBadRequest)
			return
		}
		if !hub.VerifyPIN(req.PIN) {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"ok":    false,
				"error": "Hatalı PIN / şifre",
			})
			return
		}
		token := hub.CreateSession()
		http.SetCookie(w, &http.Cookie{
			Name:     sfu.SessionCookieName,
			Value:    token,
			Path:     "/",
			HttpOnly: true,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   86400,
		})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/logout", func(w http.ResponseWriter, r *http.Request) {
		if cookie, err := r.Cookie(sfu.SessionCookieName); err == nil {
			hub.DeleteSession(cookie.Value)
		}
		http.SetCookie(w, &http.Cookie{
			Name:     sfu.SessionCookieName,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			MaxAge:   -1,
		})
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
	})

	mux.HandleFunc("/api/info", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		_ = json.NewEncoder(w).Encode(hub.Info())
	})

	// File Sharing: Upload & push to student Desktops (max 150 MB per request)
	mux.HandleFunc("/api/files/push", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !hub.IsTeacherAuthenticated(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 150<<20)
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			http.Error(w, "Dosya yükleme hatası: "+err.Error(), http.StatusBadRequest)
			return
		}

		targetID := r.FormValue("targetId")
		subfolder := r.FormValue("subfolder")

		files := r.MultipartForm.File["file"]
		if len(files) == 0 {
			http.Error(w, "Yüklenecek dosya seçilmedi", http.StatusBadRequest)
			return
		}

		var pushed []map[string]any
		for _, fh := range files {
			f, err := fh.Open()
			if err != nil {
				http.Error(w, "Dosya açılamadı: "+err.Error(), http.StatusInternalServerError)
				return
			}
			sf, saveErr := hub.SaveAndPushSharedFile(fh.Filename, subfolder, targetID, f)
			_ = f.Close()
			if saveErr != nil {
				http.Error(w, "Dosya kaydedilemedi: "+saveErr.Error(), http.StatusInternalServerError)
				return
			}
			pushed = append(pushed, map[string]any{
				"id":       sf.ID,
				"fileName": sf.FileName,
				"size":     sf.Size,
			})
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":    true,
			"files": pushed,
		})
	})

	// File Sharing: Download, Resend, Delete
	mux.HandleFunc("/api/files/", func(w http.ResponseWriter, r *http.Request) {
		rest := strings.TrimPrefix(r.URL.Path, "/api/files/")
		if rest == "" {
			http.NotFound(w, r)
			return
		}

		// POST /api/files/{id}/resend
		if strings.HasSuffix(rest, "/resend") && r.Method == http.MethodPost {
			if !hub.IsTeacherAuthenticated(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			fileID := strings.TrimSuffix(rest, "/resend")
			targetID := r.URL.Query().Get("targetId")
			if err := hub.ResendSharedFile(fileID, targetID); err != nil {
				http.Error(w, err.Error(), http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return
		}

		fileID := rest
		sf := hub.GetSharedFile(fileID)
		if sf == nil {
			http.NotFound(w, r)
			return
		}

		if r.Method == http.MethodDelete {
			if !hub.IsTeacherAuthenticated(r) {
				http.Error(w, "unauthorized", http.StatusUnauthorized)
				return
			}
			hub.DeleteSharedFile(fileID)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true})
			return
		}

		// GET download: allowed for teacher cookie, agent PIN, or valid file token
		allowed := hub.IsTeacherAuthenticated(r) ||
			(r.URL.Query().Get("pin") != "" && hub.VerifyPIN(r.URL.Query().Get("pin"))) ||
			(r.URL.Query().Get("t") != "" && r.URL.Query().Get("t") == sf.Token)
		if !allowed {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		escapedName := url.PathEscape(sf.FileName)
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q; filename*=UTF-8''%s", sf.FileName, escapedName))
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, sf.DiskPath)
	})

	// OTA Agent Update: Upload new student agent binary & push to matching connected agents
	mux.HandleFunc("/api/agent-update/push", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !hub.IsTeacherAuthenticated(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 60<<20)
		if err := r.ParseMultipartForm(20 << 20); err != nil {
			http.Error(w, "Ajan dosyası yüklenemedi: "+err.Error(), http.StatusBadRequest)
			return
		}

		fh, header, err := r.FormFile("file")
		if err != nil {
			http.Error(w, "Güncel ajan dosyası seçilmedi", http.StatusBadRequest)
			return
		}
		defer fh.Close()

		targetOS := r.FormValue("targetOs")
		targetID := r.FormValue("targetId")

		upd, saveErr := hub.SaveAndPushAgentUpdate(header.Filename, targetOS, targetID, fh)
		if saveErr != nil {
			http.Error(w, saveErr.Error(), http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"ok":           true,
			"id":           upd.ID,
			"os":           upd.OS,
			"fileName":     upd.FileName,
			"totalTargets": upd.TotalTargets,
		})
	})

	// OTA Agent Update: Authenticated binary download for student agents
	mux.HandleFunc("/api/agent-update/", func(w http.ResponseWriter, r *http.Request) {
		updateID := strings.TrimPrefix(r.URL.Path, "/api/agent-update/")
		if updateID == "" {
			http.NotFound(w, r)
			return
		}
		if !hub.IsTeacherAuthenticated(r) && !hub.VerifyPIN(r.URL.Query().Get("pin")) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		upd := hub.GetAgentUpdate(updateID)
		if upd == nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Cache-Control", "no-store")
		http.ServeFile(w, r, upd.DiskPath)
	})

	mux.HandleFunc("/teacher", serveEmbeddedFile("teacher.html", "text/html; charset=utf-8"))
	mux.HandleFunc("/teacher/", serveEmbeddedFile("teacher.html", "text/html; charset=utf-8"))
	mux.HandleFunc("/style.css", serveEmbeddedFile("style.css", "text/css; charset=utf-8"))
	mux.HandleFunc("/app.js", serveEmbeddedFile("app.js", "application/javascript; charset=utf-8"))
	mux.HandleFunc("/favicon.ico", serveEmbeddedFile("favicon.ico", "image/x-icon"))
	mux.HandleFunc("/favicon.png", serveEmbeddedFile("favicon.png", "image/png"))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}
		serveEmbeddedFile("student.html", "text/html; charset=utf-8")(w, r)
	})

	addr4 := fmt.Sprintf("0.0.0.0:%d", cfg.Port)
	ln4, err := net.Listen("tcp4", addr4)
	if err != nil {
		log.Fatalf("IPv4 %s portu dinlenemedi (başka bir uygulama kullanıyor olabilir): %v", addr4, err)
	}

	srv := &http.Server{
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// Also listen on IPv6 loopback [::1] so http://localhost:<port>/teacher connects instantly
	if ln6, err6 := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", cfg.Port)); err6 == nil {
		go func() {
			_ = srv.Serve(ln6)
		}()
	}

	info := hub.Info()
	printBanner(info, uint16(cfg.UDPMin), uint16(cfg.UDPMax), cfg.DiscoveryPort, cfg.PIN)

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, os.Interrupt, syscall.SIGTERM)

	go func() {
		<-stopCh
		log.Println("\n[Sunucu] Kapatılıyor...")
		hub.StopBroadcast()
		hub.StopRemoteControl()
		hub.SetBroadcastInputLock(false)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()

	if err := srv.Serve(ln4); err != nil && err != http.ErrServerClosed {
		log.Fatalf("Sunucu hatası: %v", err)
	}
	log.Println("[Sunucu] Güvenli şekilde kapatıldı.")
}

func printBanner(info sfu.ServerInfo, udpMin, udpMax uint16, discoveryPort int, pin string) {
	fmt.Println("============================================================")
	fmt.Println("  LANcast — Bilişim Sınıfı Kontrol & WebRTC SFU Sunucusu")
	fmt.Println("============================================================")
	fmt.Printf("  Öğretmen Paneli  : %s\n", info.TeacherURL)
	fmt.Printf("  Öğrenci Tarayıcı : %s\n", info.StudentURL)
	if len(info.LocalIPs) > 1 {
		fmt.Println("  Diğer Yerel IP   :")
		for _, ip := range info.LocalIPs[1:] {
			fmt.Printf("                     http://%s:%d\n", ip, info.Port)
		}
	}
	fmt.Printf("  Öğretmen PIN     : %s  (değiştirmek için: -pin YENISIFRE)\n", pin)
	fmt.Printf("  Varsayılan Kural : Kamera KAPALI • Genel Ses KISIK (Kilitli)\n")
	fmt.Printf("  WebRTC UDP Port  : %d - %d (LAN-only, STUN/TURN yok)\n", udpMin, udpMax)
	if discoveryPort > 0 {
		fmt.Printf("  Ajan Keşif UDP   : %d\n", discoveryPort)
	}
	fmt.Printf("  Öğrenci Ajanı    : lancast-agent-bg.exe -pin %s\n", pin)
	fmt.Println("============================================================")
	fmt.Println("  Durdurmak için CTRL+C tuşlarına basın.")
	fmt.Println()
}
