package sfu

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// RemoteInput describes a mouse or keyboard event forwarded from the teacher to a student agent.
type RemoteInput struct {
	Kind   string  `json:"kind"`             // move, mousedown, mouseup, wheel, keydown, keyup
	X      float64 `json:"x,omitempty"`      // normalized 0.0..1.0
	Y      float64 `json:"y,omitempty"`      // normalized 0.0..1.0
	Button string  `json:"button,omitempty"` // left, middle, right
	DeltaY int     `json:"deltaY,omitempty"`
	Key    string  `json:"key,omitempty"`
	Code   string  `json:"code,omitempty"`
	Ctrl   bool    `json:"ctrl,omitempty"`
	Alt    bool    `json:"alt,omitempty"`
	Shift  bool    `json:"shift,omitempty"`
	Meta   bool    `json:"meta,omitempty"`
	Text   string  `json:"text,omitempty"`
}

// ClassroomMessage represents a teacher announcement with optional clickable link.
type ClassroomMessage struct {
	ID      string `json:"id"`
	Message string `json:"message"`
	URL     string `json:"url,omitempty"`
	OpenURL bool   `json:"openUrl,omitempty"`
	SentAt  string `json:"sentAt"`
	Target  string `json:"target"`
}

// SharedFile represents a file pushed by the teacher to student Desktops (and browser viewers).
type SharedFile struct {
	ID            string          `json:"id"`
	Token         string          `json:"-"`
	FileName      string          `json:"fileName"`
	Subfolder     string          `json:"subfolder,omitempty"`
	Size          int64           `json:"size"`
	Target        string          `json:"target"`
	SentAt        string          `json:"sentAt"`
	DiskPath      string          `json:"-"`
	TotalTargets  int             `json:"totalTargets"`
	SuccessCount  int             `json:"successCount"`
	FailedCount   int             `json:"failedCount"`
	mu            sync.Mutex      `json:"-"`
	deliveredFrom map[string]bool `json:"-"`
}

// SharedFileInfo is the immutable JSON snapshot sent to the teacher panel.
type SharedFileInfo struct {
	ID           string `json:"id"`
	FileName     string `json:"fileName"`
	Subfolder    string `json:"subfolder,omitempty"`
	Size         int64  `json:"size"`
	Target       string `json:"target"`
	SentAt       string `json:"sentAt"`
	TotalTargets int    `json:"totalTargets"`
	SuccessCount int    `json:"successCount"`
	FailedCount  int    `json:"failedCount"`
}

// AgentUpdate tracks an over-the-air student agent binary update pushed by the teacher.
type AgentUpdate struct {
	ID            string
	OS            string
	FileName      string
	Size          int64
	SHA256        string
	SentAt        string
	DiskPath      string
	TotalTargets  int
	SuccessCount  int
	FailedCount   int
	mu            sync.Mutex
	reportedFrom  map[string]bool
}

// AgentUpdateInfo is the immutable JSON status sent to the teacher panel.
type AgentUpdateInfo struct {
	ID           string `json:"id"`
	OS           string `json:"os"`
	FileName     string `json:"fileName"`
	Size         int64  `json:"size"`
	SHA256       string `json:"sha256"`
	SentAt       string `json:"sentAt"`
	TotalTargets int    `json:"totalTargets"`
	SuccessCount int    `json:"successCount"`
	FailedCount  int    `json:"failedCount"`
}

// DeepFreezeRun tracks a bulk Deep Freeze activate/deactivate command sent to student PCs.
type DeepFreezeRun struct {
	ID           string
	Action       string // passive | active
	ExePath      string
	SentAt       string
	TotalTargets int
	SuccessCount int
	FailedCount  int
	mu           sync.Mutex
	reportedFrom map[string]bool
	errors       map[string]string
}

// DeepFreezeRunInfo is the immutable JSON snapshot sent to the teacher panel.
type DeepFreezeRunInfo struct {
	ID           string            `json:"id"`
	Action       string            `json:"action"`
	ExePath      string            `json:"exePath"`
	SentAt       string            `json:"sentAt"`
	TotalTargets int               `json:"totalTargets"`
	SuccessCount int               `json:"successCount"`
	FailedCount  int               `json:"failedCount"`
	Errors       map[string]string `json:"errors,omitempty"`
}

// AgentInfo is the JSON snapshot of a connected student lab agent sent to the teacher panel.
type AgentInfo struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	IP           string `json:"ip"`
	OS           string `json:"os"`
	Arch         string `json:"arch"`
	Version      string `json:"version,omitempty"`
	ConnectedAt  string `json:"connectedAt"`
	AudioMode    string `json:"audioMode"` // locked_mute | locked_unmute | free
	InputLocked  bool   `json:"inputLocked"`
	ScreenWidth  int    `json:"screenWidth"`
	ScreenHeight int    `json:"screenHeight"`
	LastError    string `json:"lastError,omitempty"`
	HasThumb     bool   `json:"hasThumb"`
}

// Agent represents a background lancast-agent process running on a student computer.
type Agent struct {
	ID          string
	IP          string
	OS          string
	Arch        string
	Version     string
	ConnectedAt time.Time
	ws          *WSClient

	mu                sync.Mutex
	name              string
	audioMode         string
	inputLocked       bool
	manualBlackLocked bool
	screenWidth       int
	screenHeight      int
	lastError         string
	lastThumb         string
	lastThumbAt       time.Time
}

type agentIncomingMessage struct {
	Type         string `json:"type"`
	Mode         string `json:"mode,omitempty"`
	Data         string `json:"data,omitempty"`
	Width        int    `json:"width,omitempty"`
	Height       int    `json:"height,omitempty"`
	AudioMode    string `json:"audioMode,omitempty"`
	InputLocked  *bool  `json:"inputLocked,omitempty"`
	ScreenWidth  int    `json:"screenWidth,omitempty"`
	ScreenHeight int    `json:"screenHeight,omitempty"`
	FileID       string `json:"fileId,omitempty"`
	FileName     string `json:"fileName,omitempty"`
	SavedPath    string `json:"savedPath,omitempty"`
	UpdateID     string `json:"updateId,omitempty"`
	RunID        string `json:"runId,omitempty"`
	OK           bool   `json:"ok,omitempty"`
	Note         string `json:"note,omitempty"`
	Error        string `json:"error,omitempty"`
}

func (h *Hub) handleAgentWS(ws *WSClient, name, ip, osName, arch, ver string) {
	id := generateID()
	if name == "" {
		name = "PC-" + id[:4]
	}
	if osName == "" {
		osName = "unknown"
	}

	primaryIP, _ := h.currentLANIPs()

	h.mu.Lock()
	monitoring := h.monitoringActive
	camBlocked := h.globalCameraBlocked
	audioMode := h.globalAudioMode
	isBroadcasting := h.broadcasting
	blackoutOn := h.blackout.Active
	baseURL := fmt.Sprintf("http://%s:%d", primaryIP, h.port)
	blackLockNow := h.globalBlackLocked && !isBroadcasting && !blackoutOn
	lockNow := h.globalBlackLocked || h.inputLockedActive || (isBroadcasting && h.lockInputOnBroadcast)

	agent := &Agent{
		ID:                id,
		IP:                ip,
		OS:                osName,
		Arch:              arch,
		Version:           ver,
		ConnectedAt:       time.Now(),
		ws:                ws,
		name:              name,
		audioMode:         audioMode,
		inputLocked:       lockNow,
		manualBlackLocked: h.globalBlackLocked,
	}
	h.agents[id] = agent
	h.mu.Unlock()

	log.Printf("[Agent] Connected: %s (%s, %s/%s, ver=%s) [id=%s]", name, ip, osName, arch, ver, id)

	// Push initial configuration & active classroom policies immediately on connect
	ws.SendJSON(map[string]any{
		"type":       "config",
		"id":         id,
		"monitoring": monitoring,
		"remote":     false,
	})
	ws.SendJSON(map[string]any{
		"type":    "camera",
		"blocked": camBlocked,
	})
	ws.SendJSON(map[string]any{
		"type": "audio",
		"mode": audioMode,
	})
	if isBroadcasting || blackoutOn {
		viewerURL := fmt.Sprintf("%s/?name=%s&kiosk=1", baseURL, url.QueryEscape(name))
		ws.SendJSON(map[string]any{
			"type":   "broadcast_viewer",
			"active": true,
			"url":    viewerURL,
		})
	}
	if lockNow {
		ws.SendJSON(map[string]any{
			"type":        "input_lock",
			"locked":      true,
			"blackScreen": blackLockNow,
		})
	}

	h.BroadcastAgentList()

	defer func() {
		h.mu.Lock()
		delete(h.agents, id)
		wasRemote := h.activeRemoteID == id
		if wasRemote {
			h.activeRemoteID = ""
		}
		teacher := h.teacher
		h.mu.Unlock()

		ws.Close()
		log.Printf("[Agent] Disconnected: %s (%s) [id=%s]", name, ip, id)
		h.BroadcastAgentList()
		if wasRemote && teacher != nil {
			teacher.ws.SendJSON(SignalMessage{
				Type:    "remote_stopped",
				ID:      id,
				Message: name + " bağlantısı kesildi.",
			})
		}
	}()

	for {
		_, raw, err := ws.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg agentIncomingMessage
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}

		switch msg.Type {
		case "frame":
			if msg.Data == "" {
				continue
			}
			if msg.Mode == "thumb" {
				agent.mu.Lock()
				agent.lastThumb = msg.Data
				agent.lastThumbAt = time.Now()
				if msg.Width > 0 {
					agent.screenWidth = msg.Width
					agent.screenHeight = msg.Height
				}
				agent.mu.Unlock()

				h.mu.RLock()
				teacher := h.teacher
				monitoringOn := h.monitoringActive
				h.mu.RUnlock()
				if teacher != nil && monitoringOn {
					teacher.ws.SendJSON(SignalMessage{
						Type:   "agent_frame",
						ID:     agent.ID,
						Mode:   "thumb",
						Width:  msg.Width,
						Height: msg.Height,
						Data:   msg.Data,
					})
				}
			} else if msg.Mode == "remote" {
				h.mu.RLock()
				teacher := h.teacher
				isActiveRemote := h.activeRemoteID == agent.ID
				h.mu.RUnlock()
				if teacher != nil && isActiveRemote {
					teacher.ws.SendJSON(SignalMessage{
						Type:   "agent_frame",
						ID:     agent.ID,
						Mode:   "remote",
						Width:  msg.Width,
						Height: msg.Height,
						Data:   msg.Data,
					})
				}
			}

		case "agent_status":
			agent.mu.Lock()
			if msg.AudioMode != "" {
				agent.audioMode = msg.AudioMode
			}
			if msg.InputLocked != nil {
				agent.inputLocked = *msg.InputLocked
			}
			if msg.ScreenWidth > 0 {
				agent.screenWidth = msg.ScreenWidth
				agent.screenHeight = msg.ScreenHeight
			}
			agent.lastError = msg.Error
			agent.mu.Unlock()

			h.BroadcastAgentList()

			if msg.Error != "" || msg.Note != "" {
				h.notifyTeacher(fmt.Sprintf("%s: %s", agent.getName(), firstNonEmpty(msg.Error, msg.Note)))
			}

		case "file_result":
			h.recordFileDelivery(msg.FileID, agent.ID, agent.getName(), msg.OK, msg.SavedPath, msg.Error)

		case "update_result":
			h.recordAgentUpdateResult(msg.UpdateID, agent.ID, agent.getName(), msg.OK, msg.Error)

		case "deepfreeze_result":
			h.recordDeepFreezeResult(msg.RunID, agent.ID, agent.getName(), msg.OK, msg.Error)
		}
	}
}

func (h *Hub) notifyTeacher(text string) {
	if text == "" {
		return
	}
	h.mu.RLock()
	teacher := h.teacher
	h.mu.RUnlock()
	if teacher != nil {
		teacher.ws.SendJSON(SignalMessage{
			Type:    "notice",
			Message: text,
		})
	}
}

func (h *Hub) notifyTeacherServerInfo() {
	h.mu.RLock()
	teacher := h.teacher
	h.mu.RUnlock()
	if teacher != nil {
		teacher.ws.SendJSON(SignalMessage{
			Type: "server_info",
			Data: h.Info(),
		})
	}
}

// BroadcastAgentList sends the live list of connected student lab agents to the teacher.
func (h *Hub) BroadcastAgentList() {
	h.mu.RLock()
	teacher := h.teacher
	if teacher == nil {
		h.mu.RUnlock()
		return
	}
	list := make([]AgentInfo, 0, len(h.agents))
	for _, a := range h.agents {
		a.mu.Lock()
		list = append(list, AgentInfo{
			ID:           a.ID,
			Name:         a.name,
			IP:           a.IP,
			OS:           a.OS,
			Arch:         a.Arch,
			Version:      a.Version,
			ConnectedAt:  a.ConnectedAt.Format("15:04:05"),
			AudioMode:    a.audioMode,
			InputLocked:  a.inputLocked,
			ScreenWidth:  a.screenWidth,
			ScreenHeight: a.screenHeight,
			LastError:    a.lastError,
			HasThumb:     a.lastThumb != "",
		})
		a.mu.Unlock()
	}
	h.mu.RUnlock()

	sort.Slice(list, func(i, j int) bool {
		if list[i].Name != list[j].Name {
			return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
		}
		return list[i].ID < list[j].ID
	})

	teacher.ws.SendJSON(SignalMessage{
		Type: "agents_update",
		Data: map[string]any{
			"count":  len(list),
			"agents": list,
		},
	})
}

func (h *Hub) sendCachedThumbnailsToTeacher(teacher *Teacher) {
	if teacher == nil {
		return
	}
	h.mu.RLock()
	agents := h.snapshotAgentsLocked()
	h.mu.RUnlock()

	for _, a := range agents {
		a.mu.Lock()
		thumb := a.lastThumb
		w := a.screenWidth
		ht := a.screenHeight
		a.mu.Unlock()
		if thumb != "" {
			teacher.ws.SendJSON(SignalMessage{
				Type:   "agent_frame",
				ID:     a.ID,
				Mode:   "thumb",
				Width:  w,
				Height: ht,
				Data:   thumb,
			})
		}
	}
}

// SetMonitoring toggles periodic thumbnail streaming on all connected agents.
func (h *Hub) SetMonitoring(active bool) {
	h.mu.Lock()
	h.monitoringActive = active
	agents := h.snapshotAgentsLocked()
	teacher := h.teacher
	h.mu.Unlock()

	for _, a := range agents {
		a.ws.SendJSON(map[string]any{
			"type":       "config",
			"monitoring": active,
		})
	}
	if active && teacher != nil {
		h.sendCachedThumbnailsToTeacher(teacher)
	}
}

// StartRemoteControl switches one agent into high-FPS native-resolution remote control mode
// and locks that student's physical keyboard & mouse (without black screen so teacher sees desktop).
func (h *Hub) StartRemoteControl(targetID string) {
	h.mu.Lock()
	prevID := h.activeRemoteID
	var prevAgent *Agent
	if prevID != "" && prevID != targetID {
		prevAgent = h.agents[prevID]
	}
	target := h.agents[targetID]
	if target != nil {
		h.activeRemoteID = targetID
	} else {
		h.activeRemoteID = ""
	}
	broadcastLocked := h.broadcasting && h.lockInputOnBroadcast
	broadcasting := h.broadcasting
	h.mu.Unlock()

	if prevAgent != nil {
		prevAgent.ws.SendJSON(map[string]any{"type": "config", "remote": false})
		prevAgent.mu.Lock()
		restoreBlack := prevAgent.manualBlackLocked && !broadcasting
		restoreLock := prevAgent.manualBlackLocked || broadcastLocked
		prevAgent.inputLocked = restoreLock
		prevAgent.mu.Unlock()
		prevAgent.ws.SendJSON(map[string]any{
			"type":        "input_lock",
			"locked":      restoreLock,
			"blackScreen": restoreBlack,
		})
	}
	if target != nil {
		target.mu.Lock()
		target.inputLocked = true
		target.mu.Unlock()
		target.ws.SendJSON(map[string]any{
			"type":        "input_lock",
			"locked":      true,
			"blackScreen": false,
		})
		target.ws.SendJSON(map[string]any{"type": "config", "remote": true})
		log.Printf("[Lab] Started remote control (student input locked) on %s (%s)", target.getName(), target.IP)
	}
	h.BroadcastAgentList()
}

// StopRemoteControl stops active remote streaming and restores the student's previous lock state.
func (h *Hub) StopRemoteControl() {
	h.mu.Lock()
	prevID := h.activeRemoteID
	h.activeRemoteID = ""
	var prevAgent *Agent
	if prevID != "" {
		prevAgent = h.agents[prevID]
	}
	broadcastLocked := h.broadcasting && h.lockInputOnBroadcast
	broadcasting := h.broadcasting
	h.mu.Unlock()

	if prevAgent != nil {
		prevAgent.ws.SendJSON(map[string]any{"type": "config", "remote": false})
		prevAgent.mu.Lock()
		restoreBlack := prevAgent.manualBlackLocked && !broadcasting
		restoreLock := prevAgent.manualBlackLocked || broadcastLocked
		prevAgent.inputLocked = restoreLock
		prevAgent.mu.Unlock()
		prevAgent.ws.SendJSON(map[string]any{
			"type":        "input_lock",
			"locked":      restoreLock,
			"blackScreen": restoreBlack,
		})
		h.BroadcastAgentList()
	}
}

// RelayRemoteInput forwards mouse/keyboard events to the actively controlled student agent.
func (h *Hub) RelayRemoteInput(targetID string, input RemoteInput) {
	h.mu.RLock()
	if targetID == "" {
		targetID = h.activeRemoteID
	}
	target := h.agents[targetID]
	h.mu.RUnlock()

	if target == nil {
		return
	}
	target.ws.SendJSON(map[string]any{
		"type":  "input",
		"input": input,
	})
}

// SendPowerCommand sends a shutdown or restart command to one or all agents.
func (h *Hub) SendPowerCommand(targetID, action string) {
	if action != "shutdown" && action != "restart" {
		return
	}
	targets := h.resolveTargetAgents(targetID)
	for _, a := range targets {
		a.ws.SendJSON(map[string]any{
			"type":   "power",
			"action": action,
		})
	}
	log.Printf("[Lab] Power command %q sent to %d agent(s)", action, len(targets))
}

// SendDeepFreezeCommand instructs connected Windows student agents to execute
// C:\Windows\pasifyap.exe (passive) or C:\Windows\aktifyap.exe (active).
func (h *Hub) SendDeepFreezeCommand(targetID, action string) {
	var exePath string
	switch action {
	case "passive":
		exePath = `C:\Windows\pasifyap.exe`
	case "active":
		exePath = `C:\Windows\aktifyap.exe`
	default:
		return
	}

	candidates := h.resolveTargetAgents(targetID)
	targets := make([]*Agent, 0, len(candidates))
	for _, a := range candidates {
		if strings.EqualFold(a.OS, "windows") {
			targets = append(targets, a)
		}
	}

	run := &DeepFreezeRun{
		ID:           generateID(),
		Action:       action,
		ExePath:      exePath,
		SentAt:       time.Now().Format("15:04:05"),
		TotalTargets: len(targets),
		reportedFrom: make(map[string]bool),
		errors:       make(map[string]string),
	}

	h.mu.Lock()
	h.lastDeepFreeze = run
	h.mu.Unlock()

	if len(targets) == 0 {
		h.notifyTeacher("Bağlı Windows öğrenci bilgisayarı bulunamadı")
		h.BroadcastDeepFreezeStatus()
		return
	}

	for _, a := range targets {
		a.ws.SendJSON(map[string]any{
			"type":   "deepfreeze",
			"runId":  run.ID,
			"action": action,
		})
	}

	log.Printf("[Lab] Deep Freeze command %q (%s) sent to %d Windows agent(s)", action, exePath, len(targets))
	h.BroadcastDeepFreezeStatus()
}

func (h *Hub) recordDeepFreezeResult(runID, agentID, agentName string, ok bool, errMsg string) {
	h.mu.RLock()
	run := h.lastDeepFreeze
	h.mu.RUnlock()
	if run == nil || (runID != "" && run.ID != runID) {
		return
	}

	run.mu.Lock()
	if !run.reportedFrom[agentID] {
		run.reportedFrom[agentID] = true
		if ok {
			run.SuccessCount++
		} else {
			run.FailedCount++
			if errMsg == "" {
				errMsg = "Çalıştırılamadı"
			}
			run.errors[agentName] = errMsg
		}
	}
	run.mu.Unlock()

	if !ok && errMsg != "" {
		h.notifyTeacher(fmt.Sprintf("%s Deep Freeze hatası: %s", agentName, errMsg))
	}
	h.BroadcastDeepFreezeStatus()
}

// BroadcastDeepFreezeStatus pushes the latest Deep Freeze execution summary to the teacher panel.
func (h *Hub) BroadcastDeepFreezeStatus() {
	h.mu.RLock()
	teacher := h.teacher
	run := h.lastDeepFreeze
	h.mu.RUnlock()
	if teacher == nil || run == nil {
		return
	}

	run.mu.Lock()
	errCopy := make(map[string]string, len(run.errors))
	for k, v := range run.errors {
		errCopy[k] = v
	}
	info := DeepFreezeRunInfo{
		ID:           run.ID,
		Action:       run.Action,
		ExePath:      run.ExePath,
		SentAt:       run.SentAt,
		TotalTargets: run.TotalTargets,
		SuccessCount: run.SuccessCount,
		FailedCount:  run.FailedCount,
		Errors:       errCopy,
	}
	run.mu.Unlock()

	teacher.ws.SendJSON(SignalMessage{
		Type: "deepfreeze_status",
		Data: info,
	})
}

// SendAudioPolicy sets the 3-way audio policy (locked_mute | locked_unmute | free)
// on one or all student agents.
func (h *Hub) SendAudioPolicy(targetID, mode string) {
	switch mode {
	case AudioModeLockedMute, AudioModeLockedUnmute, AudioModeFree:
	default:
		mode = AudioModeFree
	}

	h.mu.Lock()
	if targetID == "" || targetID == "all" {
		h.globalAudioMode = mode
	}
	targets := h.resolveTargetAgentsLocked(targetID)
	h.mu.Unlock()

	for _, a := range targets {
		a.mu.Lock()
		a.audioMode = mode
		a.mu.Unlock()
		a.ws.SendJSON(map[string]any{
			"type": "audio",
			"mode": mode,
		})
	}
	h.BroadcastAgentList()
	h.notifyTeacherServerInfo()
	log.Printf("[Lab] Audio policy=%q sent to %d agent(s) (target=%s)", mode, len(targets), targetID)
}

// SetGlobalCameraBlocked enforces the classroom-wide camera policy (default: blocked=true).
func (h *Hub) SetGlobalCameraBlocked(blocked bool) {
	h.mu.Lock()
	h.globalCameraBlocked = blocked
	agents := h.snapshotAgentsLocked()
	h.mu.Unlock()

	for _, a := range agents {
		a.ws.SendJSON(map[string]any{
			"type":    "camera",
			"blocked": blocked,
		})
	}
	h.notifyTeacherServerInfo()
	log.Printf("[Lab] Global camera blocked=%v sent to %d agent(s)", blocked, len(agents))
}

// SetLockInputOnBroadcast configures whether student keyboard/mouse are automatically locked during screen share.
func (h *Hub) SetLockInputOnBroadcast(enabled bool) {
	h.mu.Lock()
	h.lockInputOnBroadcast = enabled
	broadcasting := h.broadcasting
	h.mu.Unlock()

	if broadcasting {
		h.SetBroadcastInputLock(enabled)
	} else {
		h.notifyTeacherServerInfo()
	}
}

// SetBroadcastInputLock locks or unlocks keyboard & mouse across all connected student agents
// during screen sharing (without covering the screen in black so students can watch the stream).
func (h *Hub) SetBroadcastInputLock(locked bool) {
	h.mu.Lock()
	if !locked {
		h.globalBlackLocked = false
	}
	h.inputLockedActive = locked || h.globalBlackLocked
	activeRemote := h.activeRemoteID
	broadcasting := h.broadcasting
	agents := h.snapshotAgentsLocked()
	h.mu.Unlock()

	for _, a := range agents {
		a.mu.Lock()
		if !locked {
			a.manualBlackLocked = false
		}
		effectiveLock := locked || a.manualBlackLocked || (a.ID == activeRemote)
		effectiveBlack := a.manualBlackLocked && !broadcasting && (a.ID != activeRemote)
		a.inputLocked = effectiveLock
		a.mu.Unlock()
		a.ws.SendJSON(map[string]any{
			"type":        "input_lock",
			"locked":      effectiveLock,
			"blackScreen": effectiveBlack,
		})
	}
	h.BroadcastAgentList()
	h.notifyTeacherServerInfo()
	log.Printf("[Lab] Classroom broadcast input lock=%v sent to %d agent(s)", locked, len(agents))
}

// SendInputLock manually locks or unlocks keyboard & mouse (and optional black lock screen)
// on one or all student agents.
func (h *Hub) SendInputLock(targetID string, locked, blackScreen bool) {
	h.mu.Lock()
	if targetID == "" || targetID == "all" {
		h.globalBlackLocked = locked && blackScreen
		h.inputLockedActive = locked || (h.broadcasting && h.lockInputOnBroadcast)
	}
	activeRemote := h.activeRemoteID
	broadcasting := h.broadcasting
	targets := h.resolveTargetAgentsLocked(targetID)
	h.mu.Unlock()

	for _, a := range targets {
		a.mu.Lock()
		a.manualBlackLocked = locked && blackScreen
		a.inputLocked = locked
		a.mu.Unlock()

		effectiveBlack := locked && blackScreen && (a.ID != activeRemote) && !broadcasting
		a.ws.SendJSON(map[string]any{
			"type":        "input_lock",
			"locked":      locked,
			"blackScreen": effectiveBlack,
		})
	}
	h.BroadcastAgentList()
	h.notifyTeacherServerInfo()
	log.Printf("[Lab] Manual input lock=%v blackScreen=%v sent to %d agent(s) (target=%s)", locked, blackScreen, len(targets), targetID)
}

// SaveAndPushSharedFile stores an uploaded file and pushes it to target student desktops (and browser viewers).
func (h *Hub) SaveAndPushSharedFile(fileName, subfolder, targetID string, r io.Reader) (*SharedFile, error) {
	cleanName := sanitizeFileName(fileName)
	if cleanName == "" {
		return nil, fmt.Errorf("geçersiz dosya adı")
	}
	cleanSub := sanitizeSubfolder(subfolder)

	id := generateID()
	token := generateID() + generateID()
	diskPath := filepath.Join(h.filesDir, id+"_"+cleanName)

	dst, err := os.Create(diskPath)
	if err != nil {
		return nil, err
	}
	written, copyErr := io.Copy(dst, r)
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(diskPath)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(diskPath)
		return nil, closeErr
	}

	if targetID == "" {
		targetID = "all"
	}

	sf := &SharedFile{
		ID:            id,
		Token:         token,
		FileName:      cleanName,
		Subfolder:     cleanSub,
		Size:          written,
		Target:        targetID,
		SentAt:        time.Now().Format("15:04:05"),
		DiskPath:      diskPath,
		deliveredFrom: make(map[string]bool),
	}

	h.mu.Lock()
	h.sharedFiles[id] = sf
	h.sharedFileOrder = append([]string{id}, h.sharedFileOrder...)
	h.mu.Unlock()

	h.PushFileToTargets(sf, targetID)
	return sf, nil
}

// PushFileToTargets notifies target agents to download the file to Desktop and sends a clickable download card to browser viewers.
func (h *Hub) PushFileToTargets(sf *SharedFile, targetID string) {
	primaryIP, _ := h.currentLANIPs()

	h.mu.RLock()
	agents := h.resolveTargetAgentsLocked(targetID)
	students := h.snapshotStudentsLocked()
	var targetAgent *Agent
	if targetID != "" && targetID != "all" {
		targetAgent = h.agents[targetID]
	}
	baseURL := fmt.Sprintf("http://%s:%d", primaryIP, h.port)
	h.mu.RUnlock()

	sf.mu.Lock()
	sf.TotalTargets = len(agents)
	sf.mu.Unlock()

	for _, a := range agents {
		a.ws.SendJSON(map[string]any{
			"type":      "download_file",
			"fileId":    sf.ID,
			"fileName":  sf.FileName,
			"subfolder": sf.Subfolder,
			"size":      sf.Size,
		})
	}

	// Also notify browser students with a direct clickable download link
	downloadURL := fmt.Sprintf("%s/api/files/%s?t=%s", baseURL, sf.ID, sf.Token)
	msgEntry := ClassroomMessage{
		ID:      generateID(),
		Message: fmt.Sprintf("Öğretmen yeni bir dosya paylaştı: %s (%s)", sf.FileName, formatBytes(sf.Size)),
		URL:     downloadURL,
		SentAt:  sf.SentAt,
		Target:  targetID,
	}
	for _, s := range students {
		if targetID == "" || targetID == "all" || s.ID == targetID || (targetAgent != nil && (s.IP == targetAgent.IP || strings.EqualFold(s.getName(), targetAgent.getName()))) {
			s.ws.SendJSON(SignalMessage{
				Type: "classroom_message",
				Data: msgEntry,
			})
		}
	}

	h.BroadcastFileList()
	log.Printf("[Files] Pushed %q (%d bytes) to %d agent(s) (subfolder=%q)", sf.FileName, sf.Size, len(agents), sf.Subfolder)
}

func (h *Hub) recordFileDelivery(fileID, agentID, agentName string, ok bool, savedPath, errMsg string) {
	h.mu.RLock()
	sf := h.sharedFiles[fileID]
	h.mu.RUnlock()
	if sf == nil {
		return
	}

	sf.mu.Lock()
	if !sf.deliveredFrom[agentID] {
		sf.deliveredFrom[agentID] = true
		if ok {
			sf.SuccessCount++
		} else {
			sf.FailedCount++
		}
	}
	sf.mu.Unlock()

	h.BroadcastFileList()
	if !ok && errMsg != "" {
		h.notifyTeacher(fmt.Sprintf("%s dosya kaydetme hatası (%s): %s", agentName, sf.FileName, errMsg))
	} else if ok {
		log.Printf("[Files] %s saved %q -> %s", agentName, sf.FileName, savedPath)
	}
}

// GetSharedFile retrieves a shared file by ID.
func (h *Hub) GetSharedFile(id string) *SharedFile {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.sharedFiles[id]
}

// ResendSharedFile re-pushes an existing shared file to target agents.
func (h *Hub) ResendSharedFile(id, targetID string) error {
	sf := h.GetSharedFile(id)
	if sf == nil {
		return fmt.Errorf("dosya bulunamadı")
	}
	sf.mu.Lock()
	sf.deliveredFrom = make(map[string]bool)
	sf.SuccessCount = 0
	sf.FailedCount = 0
	if targetID == "" {
		targetID = sf.Target
	}
	sf.mu.Unlock()

	h.PushFileToTargets(sf, targetID)
	return nil
}

// DeleteSharedFile removes a shared file from memory and disk.
func (h *Hub) DeleteSharedFile(id string) {
	h.mu.Lock()
	sf, ok := h.sharedFiles[id]
	if ok {
		delete(h.sharedFiles, id)
		filtered := h.sharedFileOrder[:0]
		for _, fid := range h.sharedFileOrder {
			if fid != id {
				filtered = append(filtered, fid)
			}
		}
		h.sharedFileOrder = filtered
	}
	h.mu.Unlock()

	if ok && sf.DiskPath != "" {
		_ = os.Remove(sf.DiskPath)
	}
	h.BroadcastFileList()
}

// SaveAndPushAgentUpdate stores an uploaded student agent binary, computes its SHA-256 hash,
// and triggers an over-the-air self-update on all matching connected agents.
func (h *Hub) SaveAndPushAgentUpdate(fileName, targetOS, targetID string, r io.Reader) (*AgentUpdate, error) {
	cleanName := sanitizeFileName(fileName)
	if cleanName == "" {
		return nil, fmt.Errorf("geçersiz ajan dosya adı")
	}

	osLower := strings.ToLower(strings.TrimSpace(targetOS))
	if osLower == "" || osLower == "auto" {
		if strings.HasSuffix(strings.ToLower(cleanName), ".exe") {
			osLower = "windows"
		} else {
			osLower = "linux"
		}
	}
	if osLower != "windows" && osLower != "linux" {
		return nil, fmt.Errorf("desteklenmeyen işletim sistemi: %s", osLower)
	}

	id := generateID()
	diskPath := filepath.Join(h.filesDir, "agent_update_"+id+"_"+cleanName)

	dst, err := os.Create(diskPath)
	if err != nil {
		return nil, err
	}
	hasher := sha256.New()
	written, copyErr := io.Copy(io.MultiWriter(dst, hasher), r)
	closeErr := dst.Close()
	if copyErr != nil {
		_ = os.Remove(diskPath)
		return nil, copyErr
	}
	if closeErr != nil {
		_ = os.Remove(diskPath)
		return nil, closeErr
	}
	if written < 1024*1024 {
		_ = os.Remove(diskPath)
		return nil, fmt.Errorf("yüklenen dosya geçerli bir LANcast ajanı değil (boyut çok küçük: %s)", formatBytes(written))
	}

	sumHex := hex.EncodeToString(hasher.Sum(nil))
	candidates := h.resolveTargetAgents(targetID)
	var matching []*Agent
	for _, a := range candidates {
		if strings.EqualFold(a.OS, osLower) {
			matching = append(matching, a)
		}
	}

	upd := &AgentUpdate{
		ID:           id,
		OS:           osLower,
		FileName:     cleanName,
		Size:         written,
		SHA256:       sumHex,
		SentAt:       time.Now().Format("15:04:05"),
		DiskPath:     diskPath,
		TotalTargets: len(matching),
		reportedFrom: make(map[string]bool),
	}

	h.mu.Lock()
	h.agentUpdates[id] = upd
	h.latestUpdateID = id
	h.mu.Unlock()

	for _, a := range matching {
		a.ws.SendJSON(map[string]any{
			"type":     "self_update",
			"updateId": upd.ID,
			"fileName": upd.FileName,
			"sha256":   upd.SHA256,
			"size":     upd.Size,
		})
	}

	h.BroadcastAgentUpdateStatus()
	log.Printf("[OTA] Pushed %s agent update %q (%s, sha256=%s...) to %d matching agent(s)",
		osLower, cleanName, formatBytes(written), sumHex[:12], len(matching))
	return upd, nil
}

// GetAgentUpdate returns a stored agent update binary record by ID.
func (h *Hub) GetAgentUpdate(id string) *AgentUpdate {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.agentUpdates[id]
}

func (h *Hub) recordAgentUpdateResult(updateID, agentID, agentName string, ok bool, errMsg string) {
	h.mu.RLock()
	upd := h.agentUpdates[updateID]
	h.mu.RUnlock()
	if upd == nil {
		return
	}

	upd.mu.Lock()
	if !upd.reportedFrom[agentID] {
		upd.reportedFrom[agentID] = true
		if ok {
			upd.SuccessCount++
		} else {
			upd.FailedCount++
		}
	}
	upd.mu.Unlock()

	h.BroadcastAgentUpdateStatus()
	if !ok && errMsg != "" {
		h.notifyTeacher(fmt.Sprintf("%s ajan güncelleme hatası: %s", agentName, errMsg))
	} else if ok {
		log.Printf("[OTA] %s successfully staged update %q and is restarting", agentName, upd.FileName)
	}
}

// BroadcastAgentUpdateStatus sends the latest OTA agent update delivery progress to the teacher panel.
func (h *Hub) BroadcastAgentUpdateStatus() {
	h.mu.RLock()
	teacher := h.teacher
	latestID := h.latestUpdateID
	upd := h.agentUpdates[latestID]
	h.mu.RUnlock()

	if teacher == nil || upd == nil {
		return
	}
	upd.mu.Lock()
	info := AgentUpdateInfo{
		ID:           upd.ID,
		OS:           upd.OS,
		FileName:     upd.FileName,
		Size:         upd.Size,
		SHA256:       upd.SHA256,
		SentAt:       upd.SentAt,
		TotalTargets: upd.TotalTargets,
		SuccessCount: upd.SuccessCount,
		FailedCount:  upd.FailedCount,
	}
	upd.mu.Unlock()

	teacher.ws.SendJSON(SignalMessage{
		Type: "agent_update_status",
		Data: info,
	})
}

// BroadcastFileList sends the current shared files list & delivery stats to the teacher.
func (h *Hub) BroadcastFileList() {
	h.mu.RLock()
	teacher := h.teacher
	if teacher == nil {
		h.mu.RUnlock()
		return
	}
	list := make([]SharedFileInfo, 0, len(h.sharedFileOrder))
	for _, id := range h.sharedFileOrder {
		sf := h.sharedFiles[id]
		if sf == nil {
			continue
		}
		sf.mu.Lock()
		list = append(list, SharedFileInfo{
			ID:           sf.ID,
			FileName:     sf.FileName,
			Subfolder:    sf.Subfolder,
			Size:         sf.Size,
			Target:       sf.Target,
			SentAt:       sf.SentAt,
			TotalTargets: sf.TotalTargets,
			SuccessCount: sf.SuccessCount,
			FailedCount:  sf.FailedCount,
		})
		sf.mu.Unlock()
	}
	h.mu.RUnlock()

	teacher.ws.SendJSON(SignalMessage{
		Type: "files_update",
		Data: list,
	})
}

// SendClassroomMessage sends a rich message + optional clickable link to browser viewers and student agents.
func (h *Hub) SendClassroomMessage(targetID, message, rawURL string, openURL bool) {
	msgText := strings.TrimSpace(message)
	linkURL := sanitizeURL(rawURL)
	if msgText == "" && linkURL == "" {
		return
	}

	entry := ClassroomMessage{
		ID:      generateID(),
		Message: msgText,
		URL:     linkURL,
		OpenURL: openURL,
		SentAt:  time.Now().Format("15:04:05"),
		Target:  targetID,
	}

	h.mu.Lock()
	if targetID == "" || targetID == "all" {
		h.messages = append(h.messages, entry)
		if len(h.messages) > 20 {
			h.messages = h.messages[len(h.messages)-20:]
		}
	}
	students := h.snapshotStudentsLocked()
	var targetAgent *Agent
	if targetID != "" && targetID != "all" {
		targetAgent = h.agents[targetID]
	}
	agents := h.resolveTargetAgentsLocked(targetID)
	h.mu.Unlock()

	for _, s := range students {
		if targetID == "" || targetID == "all" || s.ID == targetID || (targetAgent != nil && (s.IP == targetAgent.IP || strings.EqualFold(s.getName(), targetAgent.getName()))) {
			s.ws.SendJSON(SignalMessage{
				Type: "classroom_message",
				Data: entry,
			})
		}
	}

	for _, a := range agents {
		a.ws.SendJSON(map[string]any{
			"type":    "message",
			"message": msgText,
			"url":     linkURL,
			"openUrl": openURL,
		})
	}
}

// SetAgentsBroadcastViewer opens or closes the fullscreen kiosk broadcast viewer
// on all connected student agents automatically when screen sharing starts/stops.
func (h *Hub) SetAgentsBroadcastViewer(active bool) {
	primaryIP, _ := h.currentLANIPs()

	h.mu.RLock()
	agents := h.snapshotAgentsLocked()
	baseURL := fmt.Sprintf("http://%s:%d", primaryIP, h.port)
	h.mu.RUnlock()

	for _, a := range agents {
		if active {
			viewerURL := fmt.Sprintf("%s/?name=%s&kiosk=1", baseURL, url.QueryEscape(a.getName()))
			a.ws.SendJSON(map[string]any{
				"type":   "broadcast_viewer",
				"active": true,
				"url":    viewerURL,
			})
		} else {
			a.ws.SendJSON(map[string]any{
				"type":   "broadcast_viewer",
				"active": false,
			})
		}
	}
	log.Printf("[Lab] Broadcast fullscreen viewer active=%v sent to %d agent(s)", active, len(agents))
}

// OpenBroadcastOnAgents instructs all connected agents to open the fullscreen student viewer.
func (h *Hub) OpenBroadcastOnAgents() {
	h.SetAgentsBroadcastViewer(true)
}

func (h *Hub) resolveTargetAgents(targetID string) []*Agent {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.resolveTargetAgentsLocked(targetID)
}

func (h *Hub) resolveTargetAgentsLocked(targetID string) []*Agent {
	if targetID == "" || targetID == "all" {
		return h.snapshotAgentsLocked()
	}
	if a, ok := h.agents[targetID]; ok {
		return []*Agent{a}
	}
	return nil
}

func (h *Hub) snapshotAgentsLocked() []*Agent {
	list := make([]*Agent, 0, len(h.agents))
	for _, a := range h.agents {
		list = append(list, a)
	}
	return list
}

func (a *Agent) getName() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.name
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func sanitizeURL(raw string) string {
	cleaned := strings.TrimSpace(raw)
	if cleaned == "" {
		return ""
	}
	lower := strings.ToLower(cleaned)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		return cleaned
	}
	if strings.Contains(cleaned, "://") || strings.HasPrefix(lower, "javascript:") || strings.HasPrefix(lower, "data:") {
		return ""
	}
	return "https://" + cleaned
}

func sanitizeFileName(name string) string {
	base := filepath.Base(strings.ReplaceAll(strings.TrimSpace(name), "\\", "/"))
	base = strings.ReplaceAll(base, "..", "_")
	for _, bad := range []string{"/", "\\", ":", "*", "?", "\"", "<", ">", "|", "\x00"} {
		base = strings.ReplaceAll(base, bad, "_")
	}
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		return ""
	}
	return base
}

func sanitizeSubfolder(sub string) string {
	s := strings.TrimSpace(sub)
	if s == "" {
		return ""
	}
	return sanitizeFileName(s)
}

func formatBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(b)/float64(div), "KMGTPE"[exp])
}

// StartDiscoveryResponder listens on UDP for LAN auto-discovery broadcasts from lancast-agent.
func (h *Hub) StartDiscoveryResponder(discoveryPort int) {
	if discoveryPort <= 0 {
		return
	}
	addr := &net.UDPAddr{IP: net.IPv4zero, Port: discoveryPort}
	conn, err := net.ListenUDP("udp4", addr)
	if err != nil {
		log.Printf("[Discovery] UDP :%d dinlenemedi: %v", discoveryPort, err)
		return
	}
	log.Printf("[Discovery] LAN otomatik keşif aktif (UDP :%d)", discoveryPort)

	go func() {
		defer conn.Close()
		buf := make([]byte, 256)
		reply := []byte(fmt.Sprintf("LANCAST_SERVER:%d", h.port))
		for {
			n, remoteAddr, err := conn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if strings.TrimSpace(string(buf[:n])) == "LANCAST_DISCOVER" {
				_, _ = conn.WriteToUDP(reply, remoteAddr)
			}
		}
	}()
}
