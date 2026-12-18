package sfu

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/pion/webrtc/v4"
)

const (
	wsWriteWait  = 8 * time.Second
	wsPongWait   = 20 * time.Second
	wsPingPeriod = 8 * time.Second
	wsMaxMsgSize = 4 * 1024 * 1024

	SessionCookieName = "lancast_session"

	AudioModeLockedMute   = "locked_mute"
	AudioModeLockedUnmute = "locked_unmute"
	AudioModeFree         = "free"
)

var wsUpgrader = websocket.Upgrader{
	ReadBufferSize:  16384,
	WriteBufferSize: 16384,
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

// SignalMessage is the unified JSON envelope sent over WebSocket.
type SignalMessage struct {
	Type      string                   `json:"type"`
	SDP       string                   `json:"sdp,omitempty"`
	Candidate *webrtc.ICECandidateInit `json:"candidate,omitempty"`
	Name      string                   `json:"name,omitempty"`
	Active    bool                     `json:"active,omitempty"`
	Message   string                   `json:"message,omitempty"`
	URL       string                   `json:"url,omitempty"`
	OpenURL   bool                     `json:"openUrl,omitempty"`
	TargetID  string                   `json:"targetId,omitempty"`
	Action      string                   `json:"action,omitempty"`
	Muted       bool                     `json:"muted,omitempty"`
	AudioMode   string                   `json:"audioMode,omitempty"`
	Blocked     bool                     `json:"blocked,omitempty"`
	Locked      bool                     `json:"locked,omitempty"`
	BlackScreen *bool                    `json:"blackScreen,omitempty"`
	Mode        string                   `json:"mode,omitempty"`
	ID        string                   `json:"id,omitempty"`
	Width     int                      `json:"width,omitempty"`
	Height    int                      `json:"height,omitempty"`
	Input     *RemoteInput             `json:"input,omitempty"`
	Data      any                      `json:"data,omitempty"`
}

// BlackoutState represents the classroom screen blackout / announcement overlay state.
type BlackoutState struct {
	Active  bool   `json:"active"`
	Message string `json:"message"`
}

// StudentInfo is the JSON snapshot of a connected browser viewer sent to the teacher panel.
type StudentInfo struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	IP          string `json:"ip"`
	State       string `json:"state"`
	ConnectedAt string `json:"connectedAt"`
}

// ServerInfo is sent to the teacher panel and /api/info.
type ServerInfo struct {
	LocalIPs             []string      `json:"localIPs"`
	PrimaryIP            string        `json:"primaryIP"`
	Port                 int           `json:"port"`
	StudentURL           string        `json:"studentURL"`
	TeacherURL           string        `json:"teacherURL"`
	Broadcasting         bool          `json:"broadcasting"`
	ViewerCount          int           `json:"viewerCount"`
	AgentCount           int           `json:"agentCount"`
	MonitoringActive     bool          `json:"monitoringActive"`
	GlobalCameraBlocked  bool          `json:"globalCameraBlocked"`
	GlobalAudioMode      string        `json:"globalAudioMode"`
	LockInputOnBroadcast bool          `json:"lockInputOnBroadcast"`
	InputLockedActive    bool          `json:"inputLockedActive"`
	RequireTeacherPin    bool          `json:"requireTeacherPin"`
	Blackout             BlackoutState `json:"blackout"`
}

// WSClient wraps a gorilla websocket connection with a single writer goroutine
// so concurrent goroutines can safely send JSON messages.
type WSClient struct {
	conn      *websocket.Conn
	send      chan []byte
	closeOnce sync.Once
	closed    chan struct{}
}

func newWSClient(conn *websocket.Conn) *WSClient {
	c := &WSClient{
		conn:   conn,
		send:   make(chan []byte, 96),
		closed: make(chan struct{}),
	}
	go c.writePump()
	return c
}

func (c *WSClient) writePump() {
	ticker := time.NewTicker(wsPingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(wsWriteWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-c.closed:
			return
		}
	}
}

func (c *WSClient) SendJSON(v any) bool {
	payload, err := json.Marshal(v)
	if err != nil {
		return false
	}
	select {
	case <-c.closed:
		return false
	default:
	}
	select {
	case c.send <- payload:
		return true
	case <-c.closed:
		return false
	default:
		return false
	}
}

func (c *WSClient) Close() {
	c.closeOnce.Do(func() {
		close(c.closed)
		_ = c.conn.Close()
	})
}

// Teacher represents the active broadcaster & lab controller session.
type Teacher struct {
	ws                *WSClient
	mu                sync.Mutex
	pc                *webrtc.PeerConnection
	pendingCandidates []webrtc.ICECandidateInit
	expectAudio       bool
	subscribeTimer    *time.Timer
	subscribedOnce    bool
}

// Student represents a single connected browser viewer.
type Student struct {
	ID                string
	IP                string
	ConnectedAt       time.Time
	ws                *WSClient
	mu                sync.Mutex
	name              string
	state             string
	pc                *webrtc.PeerConnection
	pendingCandidates []webrtc.ICECandidateInit
	disconnectTimer   *time.Timer
}

// Hub coordinates the teacher broadcaster, WebRTC viewers, student lab agents,
// shared files, authentication sessions, and classroom policies.
type Hub struct {
	mu           sync.RWMutex
	api          *webrtc.API
	teacher      *Teacher
	students     map[string]*Student
	agents       map[string]*Agent
	sessions          map[string]time.Time
	pin               string
	requireTeacherPin bool
	videoTrack        *webrtc.TrackLocalStaticRTP
	audioTrack   *webrtc.TrackLocalStaticRTP
	videoSSRC    uint32
	broadcasting bool
	blackout     BlackoutState
	lastPLI      time.Time

	monitoringActive     bool
	activeRemoteID       string
	globalCameraBlocked  bool   // defaults to true (camera blocked classroom-wide)
	globalAudioMode      string // locked_mute | locked_unmute | free
	lockInputOnBroadcast bool   // defaults to true (locks student mouse+keyboard while broadcasting)
	inputLockedActive    bool
	globalBlackLocked    bool

	messages        []ClassroomMessage
	sharedFiles     map[string]*SharedFile
	sharedFileOrder []string
	agentUpdates    map[string]*AgentUpdate
	latestUpdateID  string
	lastDeepFreeze  *DeepFreezeRun
	filesDir        string

	port      int
	localIPs  []string
	primaryIP string
}

// NewHub initializes a new LAN-only WebRTC SFU + Lab Control Hub.
func NewHub(port int, udpMin, udpMax uint16, pin string) (*Hub, error) {
	api, err := newWebRTCAPI(udpMin, udpMax)
	if err != nil {
		return nil, err
	}

	filesDir, err := os.MkdirTemp("", "lancast-files-*")
	if err != nil {
		return nil, fmt.Errorf("geçici dosya klasörü oluşturulamadı: %w", err)
	}

	ips := DetectLocalIPs()
	primaryIP := "127.0.0.1"
	if len(ips) > 0 {
		primaryIP = ips[0]
	}

	return &Hub{
		api:                  api,
		students:             make(map[string]*Student),
		agents:               make(map[string]*Agent),
		sessions:             make(map[string]time.Time),
		sharedFiles:          make(map[string]*SharedFile),
		agentUpdates:         make(map[string]*AgentUpdate),
		filesDir:             filesDir,
		pin:                  strings.TrimSpace(pin),
		globalCameraBlocked:  true,                // Varsayılan olarak kamera kapalı
		globalAudioMode:      AudioModeLockedMute, // Varsayılan olarak genel ses kısık (kilitli)
		lockInputOnBroadcast: true,                // Yayın sırasında öğrenci klavye/fare kilitli
		port:                 port,
		localIPs:             ips,
		primaryIP:            primaryIP,
	}, nil
}

// CleanupFiles removes the temporary directory used for shared files.
func (h *Hub) CleanupFiles() {
	if h.filesDir != "" {
		_ = os.RemoveAll(h.filesDir)
	}
}

// VerifyPIN performs a constant-time PIN comparison.
func (h *Hub) VerifyPIN(candidate string) bool {
	h.mu.RLock()
	currentPin := h.pin
	h.mu.RUnlock()
	if currentPin == "" {
		return true
	}
	return subtle.ConstantTimeCompare([]byte(strings.TrimSpace(candidate)), []byte(currentPin)) == 1
}

// SetPIN updates the teacher/agent PIN at runtime.
func (h *Hub) SetPIN(newPIN string) {
	cleaned := strings.TrimSpace(newPIN)
	if cleaned == "" {
		return
	}
	h.mu.Lock()
	h.pin = cleaned
	h.mu.Unlock()
}

// RequireTeacherPin returns whether the teacher panel requires a PIN login on localhost startup.
func (h *Hub) RequireTeacherPin() bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.requireTeacherPin
}

// SetRequireTeacherPin toggles whether localhost access to the teacher panel asks for a PIN.
func (h *Hub) SetRequireTeacherPin(required bool) {
	h.mu.Lock()
	h.requireTeacherPin = required
	h.mu.Unlock()
	h.notifyTeacherServerInfo()
}

// IsLoopbackRequest returns true if the HTTP request originates from localhost (127.0.0.1 or ::1).
func IsLoopbackRequest(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

// CreateSession creates a new authenticated teacher session token.
func (h *Hub) CreateSession() string {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	token := hex.EncodeToString(b)

	h.mu.Lock()
	h.sessions[token] = time.Now().Add(24 * time.Hour)
	h.mu.Unlock()
	return token
}

// DeleteSession invalidates a session token.
func (h *Hub) DeleteSession(token string) {
	if token == "" {
		return
	}
	h.mu.Lock()
	delete(h.sessions, token)
	h.mu.Unlock()
}

// IsTeacherAuthenticated checks whether the HTTP request is allowed to access teacher controls.
// When requireTeacherPin is false, direct localhost requests are allowed without login while
// remote LAN requests still require PIN authentication.
func (h *Hub) IsTeacherAuthenticated(r *http.Request) bool {
	h.mu.RLock()
	currentPin := h.pin
	reqPin := h.requireTeacherPin
	h.mu.RUnlock()

	if currentPin == "" {
		return true
	}
	if !reqPin && IsLoopbackRequest(r) {
		return true
	}
	cookie, err := r.Cookie(SessionCookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	h.mu.RLock()
	exp, ok := h.sessions[cookie.Value]
	h.mu.RUnlock()
	if !ok {
		return false
	}
	if time.Now().After(exp) {
		h.DeleteSession(cookie.Value)
		return false
	}
	return true
}

// currentLANIPs dynamically refreshes detected local IPv4 addresses so that
// starting at Windows/Linux boot before DHCP finishes never traps primaryIP at 127.0.0.1.
func (h *Hub) currentLANIPs() (string, []string) {
	ips := DetectLocalIPs()
	primary := "127.0.0.1"
	if len(ips) > 0 {
		primary = ips[0]
	}
	h.mu.Lock()
	h.localIPs = ips
	h.primaryIP = primary
	h.mu.Unlock()
	return primary, ips
}

// Info returns the current server metadata and status.
func (h *Hub) Info() ServerInfo {
	primaryIP, localIPs := h.currentLANIPs()

	h.mu.RLock()
	defer h.mu.RUnlock()

	return ServerInfo{
		LocalIPs:             append([]string(nil), localIPs...),
		PrimaryIP:            primaryIP,
		Port:                 h.port,
		StudentURL:           fmt.Sprintf("http://%s:%d", primaryIP, h.port),
		TeacherURL:           fmt.Sprintf("http://localhost:%d/teacher", h.port),
		Broadcasting:         h.broadcasting,
		ViewerCount:          len(h.students),
		AgentCount:           len(h.agents),
		MonitoringActive:     h.monitoringActive,
		GlobalCameraBlocked:  h.globalCameraBlocked,
		GlobalAudioMode:      h.globalAudioMode,
		LockInputOnBroadcast: h.lockInputOnBroadcast,
		InputLockedActive:    h.inputLockedActive,
		RequireTeacherPin:    h.requireTeacherPin,
		Blackout:             h.blackout,
	}
}

// ServeWS upgrades HTTP requests to WebSocket connections for teacher, student, or lab agent.
func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	role := r.URL.Query().Get("role")
	switch role {
	case "teacher":
		if !h.IsTeacherAuthenticated(r) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
	case "agent":
		if !h.VerifyPIN(r.URL.Query().Get("pin")) {
			http.Error(w, "invalid pin", http.StatusUnauthorized)
			return
		}
	case "student":
	default:
		http.Error(w, "invalid role", http.StatusBadRequest)
		return
	}

	conn, err := wsUpgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[WS] upgrade error (%s): %v", role, err)
		return
	}

	conn.SetReadLimit(wsMaxMsgSize)
	_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
	conn.SetPongHandler(func(string) error {
		_ = conn.SetReadDeadline(time.Now().Add(wsPongWait))
		return nil
	})

	wsClient := newWSClient(conn)

	switch role {
	case "teacher":
		h.handleTeacherWS(wsClient)
	case "agent":
		name := sanitizeName(r.URL.Query().Get("name"))
		osName := sanitizeName(r.URL.Query().Get("os"))
		arch := sanitizeName(r.URL.Query().Get("arch"))
		ver := sanitizeName(r.URL.Query().Get("ver"))
		ip := extractClientIP(r)
		h.handleAgentWS(wsClient, name, ip, osName, arch, ver)
	case "student":
		name := sanitizeName(r.URL.Query().Get("name"))
		ip := extractClientIP(r)
		h.handleStudentWS(wsClient, name, ip)
	}
}

func (h *Hub) handleTeacherWS(ws *WSClient) {
	teacher := &Teacher{ws: ws}

	h.mu.Lock()
	oldTeacher := h.teacher
	h.teacher = teacher
	h.mu.Unlock()

	if oldTeacher != nil {
		log.Println("[Teacher] Replacing previous teacher session")
		h.stopBroadcastLockedOrUnlocked(oldTeacher, true)
		oldTeacher.ws.Close()
	}

	log.Println("[Teacher] Connected")
	ws.SendJSON(SignalMessage{
		Type: "server_info",
		Data: h.Info(),
	})
	h.BroadcastStudentList()
	h.BroadcastAgentList()
	h.BroadcastFileList()
	h.BroadcastAgentUpdateStatus()
	h.BroadcastDeepFreezeStatus()
	h.sendCachedThumbnailsToTeacher(teacher)

	defer func() {
		log.Println("[Teacher] Disconnected")
		h.stopBroadcastLockedOrUnlocked(teacher, true)

		h.mu.Lock()
		isCurrent := h.teacher == teacher
		if isCurrent {
			h.teacher = nil
		}
		h.mu.Unlock()

		if isCurrent {
			h.SetMonitoring(false)
			h.StopRemoteControl()
			h.SetBroadcastInputLock(false)
		}
		ws.Close()
	}()

	for {
		_, raw, err := ws.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg SignalMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			log.Printf("[Teacher] Invalid JSON: %v", err)
			continue
		}

		switch msg.Type {
		case "offer":
			if err := h.HandleTeacherOffer(teacher, msg.SDP); err != nil {
				log.Printf("[Teacher] Offer error: %v", err)
				ws.SendJSON(SignalMessage{Type: "error", Message: "Yayın başlatılamadı: " + err.Error()})
			}
		case "candidate":
			if msg.Candidate != nil {
				h.HandleTeacherCandidate(teacher, *msg.Candidate)
			}
		case "stop_broadcast":
			h.StopBroadcast()
		case "blackout":
			h.SetBlackout(msg.Active, msg.Message)
		case "request_fullscreen":
			h.BroadcastFullscreenRequest()

		// Lab Control Commands
		case "set_monitoring":
			h.SetMonitoring(msg.Active)
		case "start_remote":
			h.StartRemoteControl(msg.TargetID)
		case "stop_remote":
			h.StopRemoteControl()
		case "remote_input":
			if msg.Input != nil {
				h.RelayRemoteInput(msg.TargetID, *msg.Input)
			}
		case "power_cmd":
			h.SendPowerCommand(msg.TargetID, msg.Action)
		case "deepfreeze_cmd":
			h.SendDeepFreezeCommand(msg.TargetID, msg.Action)
		case "audio_cmd":
			mode := msg.AudioMode
			if mode == "" {
				if msg.Muted {
					mode = AudioModeLockedMute
				} else {
					mode = AudioModeFree
				}
			}
			h.SendAudioPolicy(msg.TargetID, mode)
		case "camera_cmd":
			// Camera is strictly a global classroom policy
			h.SetGlobalCameraBlocked(msg.Blocked)
		case "set_lock_on_broadcast":
			h.SetLockInputOnBroadcast(msg.Active)
		case "input_lock_cmd":
			black := true
			if msg.BlackScreen != nil {
				black = *msg.BlackScreen
			}
			h.SendInputLock(msg.TargetID, msg.Locked, black)
		case "send_message":
			h.SendClassroomMessage(msg.TargetID, msg.Message, msg.URL, msg.OpenURL)
		case "open_broadcast_on_agents":
			h.OpenBroadcastOnAgents()
		}
	}
}

func (h *Hub) handleStudentWS(ws *WSClient, name, ip string) {
	id := generateID()
	if name == "" {
		name = "Öğrenci-" + id[:4]
	}

	student := &Student{
		ID:          id,
		IP:          ip,
		ConnectedAt: time.Now(),
		ws:          ws,
		name:        name,
		state:       "Bekliyor",
	}

	h.mu.Lock()
	h.students[id] = student
	broadcasting := h.broadcasting
	blackout := h.blackout
	hasVideo := h.videoTrack != nil
	recentMsgs := append([]ClassroomMessage(nil), h.messages...)
	h.mu.Unlock()

	log.Printf("[Student] Connected: %s (%s) [id=%s]", name, ip, id)

	ws.SendJSON(SignalMessage{
		Type: "welcome",
		Data: map[string]any{
			"id":           id,
			"name":         name,
			"broadcasting": broadcasting,
			"blackout":     blackout,
			"messages":     recentMsgs,
		},
	})
	h.BroadcastStudentList()

	if broadcasting && hasVideo {
		go h.SubscribeStudent(student)
	}

	defer func() {
		h.cleanupStudentPeerConnection(student, nil)

		h.mu.Lock()
		delete(h.students, id)
		h.mu.Unlock()

		ws.Close()
		log.Printf("[Student] Disconnected: %s (%s) [id=%s]", student.getName(), ip, id)
		h.BroadcastStudentList()
	}()

	for {
		_, raw, err := ws.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg SignalMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "set_name":
			newName := sanitizeName(msg.Name)
			if newName != "" {
				student.mu.Lock()
				student.name = newName
				student.mu.Unlock()
				h.BroadcastStudentList()
			}
		case "answer":
			if err := h.HandleStudentAnswer(student, msg.SDP); err != nil {
				log.Printf("[Student %s] Answer error: %v", id, err)
			}
		case "candidate":
			if msg.Candidate != nil {
				h.HandleStudentCandidate(student, *msg.Candidate)
			}
		case "request_stream":
			h.mu.RLock()
			live := h.broadcasting && h.videoTrack != nil
			h.mu.RUnlock()
			if live {
				go h.SubscribeStudent(student)
			}
		}
	}
}

// SetBlackout toggles the classroom blackout / announcement screen on all students.
// Automatically opens the fullscreen kiosk viewer on all connected agents when enabled,
// and closes it when disabled (unless a screen-share broadcast is currently live).
func (h *Hub) SetBlackout(active bool, message string) {
	msg := strings.TrimSpace(message)
	if active && msg == "" {
		msg = "Beni Dinleyin"
	}

	h.mu.Lock()
	h.blackout = BlackoutState{
		Active:  active,
		Message: msg,
	}
	students := h.snapshotStudentsLocked()
	teacher := h.teacher
	stillBroadcasting := h.broadcasting
	h.mu.Unlock()

	payload := SignalMessage{
		Type:    "blackout",
		Active:  active,
		Message: msg,
	}
	for _, s := range students {
		s.ws.SendJSON(payload)
	}

	if active {
		h.SetAgentsBroadcastViewer(true)
	} else if !stillBroadcasting {
		h.SetAgentsBroadcastViewer(false)
	}

	if teacher != nil {
		teacher.ws.SendJSON(SignalMessage{
			Type: "server_info",
			Data: h.Info(),
		})
	}
	log.Printf("[Classroom] Blackout=%v message=%q (broadcasting=%v)", active, msg, stillBroadcasting)
}

// BroadcastFullscreenRequest asks all student screens to display/trigger fullscreen.
func (h *Hub) BroadcastFullscreenRequest() {
	h.mu.RLock()
	students := h.snapshotStudentsLocked()
	h.mu.RUnlock()

	payload := SignalMessage{Type: "request_fullscreen"}
	for _, s := range students {
		s.ws.SendJSON(payload)
	}
	log.Printf("[Classroom] Fullscreen request sent to %d students", len(students))
}

// BroadcastStudentList sends the live list of connected browser viewers to the teacher.
func (h *Hub) BroadcastStudentList() {
	h.mu.RLock()
	teacher := h.teacher
	if teacher == nil {
		h.mu.RUnlock()
		return
	}
	list := make([]StudentInfo, 0, len(h.students))
	for _, s := range h.students {
		s.mu.Lock()
		list = append(list, StudentInfo{
			ID:          s.ID,
			Name:        s.name,
			IP:          s.IP,
			State:       s.state,
			ConnectedAt: s.ConnectedAt.Format("15:04:05"),
		})
		s.mu.Unlock()
	}
	h.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].Name != list[j].Name {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		}
		return list[i].ID < list[j].ID
	})

	teacher.ws.SendJSON(SignalMessage{
		Type: "students_update",
		Data: map[string]any{
			"count":    len(list),
			"students": list,
		},
	})
}

func (h *Hub) snapshotStudentsLocked() []*Student {
	list := make([]*Student, 0, len(h.students))
	for _, s := range h.students {
		list = append(list, s)
	}
	return list
}

func (s *Student) getName() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.name
}

func (s *Student) setState(state string) {
	s.mu.Lock()
	s.state = state
	s.mu.Unlock()
}

func sanitizeName(raw string) string {
	cleaned := strings.TrimSpace(raw)
	runes := []rune(cleaned)
	if len(runes) > 32 {
		cleaned = string(runes[:32])
	}
	return cleaned
}

func extractClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	if host == "::1" {
		return "127.0.0.1"
	}
	return host
}

func generateID() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}

// DetectLocalIPs returns private IPv4 LAN addresses sorted by likelihood of being
// the primary school/office LAN interface (works even completely offline / air-gapped).
func DetectLocalIPs() []string {
	var preferred string
	if conn, err := net.Dial("udp4", "192.0.2.1:80"); err == nil {
		if localAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok && localAddr.IP != nil {
			ip4 := localAddr.IP.To4()
			if ip4 != nil && !ip4.IsLoopback() {
				preferred = ip4.String()
			}
		}
		_ = conn.Close()
	}

	type candidate struct {
		ip       string
		priority int
	}

	seen := make(map[string]bool)
	var candidates []candidate

	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			ifaceLower := strings.ToLower(iface.Name)
			isVirtual := strings.Contains(ifaceLower, "docker") ||
				strings.Contains(ifaceLower, "wsl") ||
				strings.Contains(ifaceLower, "vethernet") ||
				strings.Contains(ifaceLower, "virtual") ||
				strings.Contains(ifaceLower, "vmware") ||
				strings.Contains(ifaceLower, "vbox") ||
				strings.Contains(ifaceLower, "tailscale") ||
				strings.Contains(ifaceLower, "zerotier")

			addrs, err := iface.Addrs()
			if err != nil {
				continue
			}
			for _, addr := range addrs {
				var ip net.IP
				switch v := addr.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				ip4 := ip.To4()
				if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() {
					continue
				}
				ipStr := ip4.String()
				if seen[ipStr] {
					continue
				}
				seen[ipStr] = true

				prio := 50
				if ipStr == preferred && !isVirtual {
					prio = 1
				} else if isVirtual {
					prio = 90
				} else if ip4[0] == 192 && ip4[1] == 168 {
					prio = 10
				} else if ip4[0] == 10 {
					prio = 20
				} else if ip4[0] == 172 && ip4[1] >= 16 && ip4[1] <= 31 {
					prio = 30
				}
				if ipStr == preferred && prio > 5 {
					prio = 5
				}
				candidates = append(candidates, candidate{ip: ipStr, priority: prio})
			}
		}
	}

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].priority != candidates[j].priority {
			return candidates[i].priority < candidates[j].priority
		}
		return candidates[i].ip < candidates[j].ip
	})

	result := make([]string, 0, len(candidates))
	for _, c := range candidates {
		result = append(result, c.ip)
	}
	if len(result) == 0 && preferred != "" {
		result = append(result, preferred)
	}
	if len(result) == 0 {
		result = append(result, "127.0.0.1")
	}
	return result
}
