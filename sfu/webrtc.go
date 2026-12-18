package sfu

import (
	"errors"
	"io"
	"log"
	"strings"
	"time"

	"github.com/pion/rtcp"
	"github.com/pion/webrtc/v4"
)

// lanWebRTCConfig uses an empty ICEServers slice so WebRTC operates 100% offline
// over local LAN host/peer-reflexive candidates without STUN/TURN.
var lanWebRTCConfig = webrtc.Configuration{
	ICEServers: []webrtc.ICEServer{},
}

func newWebRTCAPI(udpMin, udpMax uint16) (*webrtc.API, error) {
	mediaEngine := &webrtc.MediaEngine{}
	if err := mediaEngine.RegisterDefaultCodecs(); err != nil {
		return nil, err
	}

	settingEngine := webrtc.SettingEngine{}
	settingEngine.SetNetworkTypes([]webrtc.NetworkType{
		webrtc.NetworkTypeUDP4,
	})
	if udpMin > 0 && udpMax >= udpMin {
		if err := settingEngine.SetEphemeralUDPPortRange(udpMin, udpMax); err != nil {
			return nil, err
		}
	}

	return webrtc.NewAPI(
		webrtc.WithMediaEngine(mediaEngine),
		webrtc.WithSettingEngine(settingEngine),
	), nil
}

// HandleTeacherOffer accepts the teacher's WebRTC offer, sets up zero-reencode
// RTP forwarding tracks, and replies with an SDP answer.
func (h *Hub) HandleTeacherOffer(teacher *Teacher, offerSDP string) error {
	// Stop any previous broadcast cleanly before starting a new one
	h.stopBroadcastLockedOrUnlocked(teacher, false)

	pc, err := h.api.NewPeerConnection(lanWebRTCConfig)
	if err != nil {
		return err
	}

	expectAudio := strings.Contains(offerSDP, "m=audio")

	teacher.mu.Lock()
	teacher.pc = pc
	teacher.pendingCandidates = nil
	teacher.expectAudio = expectAudio
	teacher.subscribedOnce = false
	if teacher.subscribeTimer != nil {
		teacher.subscribeTimer.Stop()
		teacher.subscribeTimer = nil
	}
	teacher.mu.Unlock()

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		teacher.ws.SendJSON(SignalMessage{
			Type:      "candidate",
			Candidate: &init,
		})
	})

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		log.Printf("[Teacher ICE] State: %s", state.String())
		switch state {
		case webrtc.ICEConnectionStateFailed, webrtc.ICEConnectionStateClosed:
			teacher.mu.Lock()
			isCurrent := teacher.pc == pc
			teacher.mu.Unlock()
			if isCurrent {
				h.stopBroadcastLockedOrUnlocked(teacher, true)
			}
		}
	})

	pc.OnTrack(func(remoteTrack *webrtc.TrackRemote, receiver *webrtc.RTPReceiver) {
		kind := remoteTrack.Kind()
		codec := remoteTrack.Codec()
		log.Printf("[SFU] Received teacher track: kind=%s mime=%s clock=%d ssrc=%d",
			kind.String(), codec.MimeType, codec.ClockRate, remoteTrack.SSRC())

		trackID := "video"
		if kind == webrtc.RTPCodecTypeAudio {
			trackID = "audio"
		}

		localTrack, err := webrtc.NewTrackLocalStaticRTP(
			codec.RTPCodecCapability,
			trackID,
			"lancast-stream",
		)
		if err != nil {
			log.Printf("[SFU] Failed to create local track (%s): %v", trackID, err)
			return
		}

		// Register track on hub
		h.mu.Lock()
		if h.teacher != teacher {
			h.mu.Unlock()
			return
		}
		if kind == webrtc.RTPCodecTypeVideo {
			h.videoTrack = localTrack
			h.videoSSRC = uint32(remoteTrack.SSRC())
		} else if kind == webrtc.RTPCodecTypeAudio {
			h.audioTrack = localTrack
		}
		h.broadcasting = true
		hasVideo := h.videoTrack != nil
		hasAudio := h.audioTrack != nil
		shouldLockInput := h.lockInputOnBroadcast
		h.mu.Unlock()

		// Open fullscreen kiosk broadcast viewer & lock student keyboard/mouse on all connected agents
		if kind == webrtc.RTPCodecTypeVideo && hasVideo {
			h.SetAgentsBroadcastViewer(true)
			if shouldLockInput {
				h.SetBroadcastInputLock(true)
			}
		}

		// Notify teacher that broadcast is live
		teacher.ws.SendJSON(SignalMessage{
			Type: "server_info",
			Data: h.Info(),
		})

		// Coordinate subscribing all waiting students so video + optional audio
		// are bundled cleanly into a single Offer whenever possible.
		h.scheduleStudentSubscriptions(teacher, hasVideo, hasAudio)

		// Drain incoming RTCP packets from the teacher receiver
		go func() {
			for {
				if _, _, rtcpErr := receiver.ReadRTCP(); rtcpErr != nil {
					return
				}
			}
		}()

		// Zero-reencode RTP forwarding loop: forward packets straight to all bound students
		rtpBuf := make([]byte, 4096)
		for {
			n, _, readErr := remoteTrack.Read(rtpBuf)
			if readErr != nil {
				if !errors.Is(readErr, io.EOF) {
					log.Printf("[SFU] Teacher track read stopped (%s): %v", trackID, readErr)
				}
				return
			}
			if _, writeErr := localTrack.Write(rtpBuf[:n]); writeErr != nil && !errors.Is(writeErr, io.ErrClosedPipe) {
				log.Printf("[SFU] Local track write error (%s): %v", trackID, writeErr)
				return
			}
		}
	})

	offer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeOffer,
		SDP:  offerSDP,
	}
	if err := pc.SetRemoteDescription(offer); err != nil {
		_ = pc.Close()
		return err
	}

	// Flush any ICE candidates that arrived before SetRemoteDescription completed
	teacher.mu.Lock()
	queued := teacher.pendingCandidates
	teacher.pendingCandidates = nil
	teacher.mu.Unlock()
	for _, cand := range queued {
		if addErr := pc.AddICECandidate(cand); addErr != nil {
			log.Printf("[Teacher] Queued ICE candidate error: %v", addErr)
		}
	}

	answer, err := pc.CreateAnswer(nil)
	if err != nil {
		_ = pc.Close()
		return err
	}
	if err := pc.SetLocalDescription(answer); err != nil {
		_ = pc.Close()
		return err
	}

	teacher.ws.SendJSON(SignalMessage{
		Type: "answer",
		SDP:  answer.SDP,
	})
	log.Println("[Teacher] Answer sent, awaiting media tracks...")
	return nil
}

func (h *Hub) scheduleStudentSubscriptions(teacher *Teacher, hasVideo, hasAudio bool) {
	teacher.mu.Lock()
	defer teacher.mu.Unlock()

	if !hasVideo {
		return
	}

	// Already subscribed once (e.g. audio arrived late): re-subscribe students so they receive audio too
	if teacher.subscribedOnce {
		if hasAudio {
			go h.subscribeAllStudents()
		}
		return
	}

	// If no audio expected, or both video & audio are already here, subscribe immediately
	if !teacher.expectAudio || (hasVideo && hasAudio) {
		if teacher.subscribeTimer != nil {
			teacher.subscribeTimer.Stop()
			teacher.subscribeTimer = nil
		}
		teacher.subscribedOnce = true
		go h.subscribeAllStudents()
		return
	}

	// Video arrived first and audio is expected: wait briefly (250ms) for audio track
	if teacher.subscribeTimer == nil {
		teacher.subscribeTimer = time.AfterFunc(250*time.Millisecond, func() {
			teacher.mu.Lock()
			if teacher.subscribedOnce {
				teacher.mu.Unlock()
				return
			}
			teacher.subscribedOnce = true
			teacher.subscribeTimer = nil
			teacher.mu.Unlock()
			h.subscribeAllStudents()
		})
	}
}

func (h *Hub) subscribeAllStudents() {
	h.mu.RLock()
	if !h.broadcasting || h.videoTrack == nil {
		h.mu.RUnlock()
		return
	}
	students := h.snapshotStudentsLocked()
	h.mu.RUnlock()

	log.Printf("[SFU] Subscribing %d connected students to live stream", len(students))
	for _, student := range students {
		go h.SubscribeStudent(student)
	}
}

// HandleTeacherCandidate adds an incoming trickle ICE candidate to the teacher PeerConnection.
func (h *Hub) HandleTeacherCandidate(teacher *Teacher, candidate webrtc.ICECandidateInit) {
	teacher.mu.Lock()
	pc := teacher.pc
	if pc == nil || pc.RemoteDescription() == nil {
		teacher.pendingCandidates = append(teacher.pendingCandidates, candidate)
		teacher.mu.Unlock()
		return
	}
	teacher.mu.Unlock()

	if err := pc.AddICECandidate(candidate); err != nil {
		log.Printf("[Teacher] AddICECandidate error: %v", err)
	}
}

// StopBroadcast ends the current broadcast, closes all subscriber PeerConnections,
// closes student kiosk viewers, unlocks input, and notifies every student to return to waiting.
func (h *Hub) StopBroadcast() {
	h.mu.RLock()
	teacher := h.teacher
	h.mu.RUnlock()
	h.stopBroadcastLockedOrUnlocked(teacher, true)
}

func (h *Hub) stopBroadcastLockedOrUnlocked(expectedTeacher *Teacher, forceResetAgents bool) {
	h.mu.Lock()
	if expectedTeacher != nil && h.teacher != nil && h.teacher != expectedTeacher {
		// Only clean up the stale teacher's own PeerConnection
		h.mu.Unlock()
		closeTeacherPC(expectedTeacher)
		return
	}
	wasBroadcasting := h.broadcasting || h.videoTrack != nil || h.audioTrack != nil
	blackoutActive := h.blackout.Active
	h.broadcasting = false
	h.videoTrack = nil
	h.audioTrack = nil
	h.videoSSRC = 0
	students := h.snapshotStudentsLocked()
	activeTeacher := h.teacher
	h.mu.Unlock()

	if expectedTeacher != nil {
		closeTeacherPC(expectedTeacher)
	} else if activeTeacher != nil {
		closeTeacherPC(activeTeacher)
	}

	for _, s := range students {
		h.cleanupStudentPeerConnection(s, nil)
		s.setState("Bekliyor")
		if wasBroadcasting {
			s.ws.SendJSON(SignalMessage{Type: "stream_stopped"})
		}
	}

	// Close fullscreen kiosk viewer (unless blackout announcement is still active) and unlock input
	if wasBroadcasting || forceResetAgents {
		if !blackoutActive {
			h.SetAgentsBroadcastViewer(false)
		}
		h.SetBroadcastInputLock(false)
	}

	if activeTeacher != nil && wasBroadcasting {
		activeTeacher.ws.SendJSON(SignalMessage{
			Type: "server_info",
			Data: h.Info(),
		})
	}
	if wasBroadcasting {
		log.Println("[SFU] Broadcast stopped and subscriber sessions cleaned up")
		h.BroadcastStudentList()
	}
}

func closeTeacherPC(t *Teacher) {
	if t == nil {
		return
	}
	t.mu.Lock()
	if t.subscribeTimer != nil {
		t.subscribeTimer.Stop()
		t.subscribeTimer = nil
	}
	pc := t.pc
	t.pc = nil
	t.pendingCandidates = nil
	t.mu.Unlock()

	if pc != nil {
		_ = pc.Close()
	}
}

// SubscribeStudent creates a dedicated WebRTC PeerConnection for a student,
// attaches the shared TrackLocalStaticRTP track(s), and sends an SDP Offer.
func (h *Hub) SubscribeStudent(student *Student) {
	h.mu.RLock()
	if !h.broadcasting || h.videoTrack == nil {
		h.mu.RUnlock()
		return
	}
	videoTrack := h.videoTrack
	audioTrack := h.audioTrack
	h.mu.RUnlock()

	// Clean up any previous PeerConnection for this student
	h.cleanupStudentPeerConnection(student, nil)

	pc, err := h.api.NewPeerConnection(lanWebRTCConfig)
	if err != nil {
		log.Printf("[Student %s] Failed to create PeerConnection: %v", student.ID, err)
		return
	}

	videoSender, err := pc.AddTrack(videoTrack)
	if err != nil {
		log.Printf("[Student %s] Failed to add video track: %v", student.ID, err)
		_ = pc.Close()
		return
	}

	// Listen for student RTCP feedback (PLI/FIR) to request fresh keyframes from the teacher
	go func() {
		for {
			pkts, _, rtcpErr := videoSender.ReadRTCP()
			if rtcpErr != nil {
				return
			}
			for _, pkt := range pkts {
				switch pkt.(type) {
				case *rtcp.PictureLossIndication, *rtcp.FullIntraRequest:
					h.SendPLI(false)
				}
			}
		}
	}()

	if audioTrack != nil {
		audioSender, err := pc.AddTrack(audioTrack)
		if err != nil {
			log.Printf("[Student %s] Failed to add audio track: %v", student.ID, err)
		} else {
			go func() {
				for {
					if _, _, rtcpErr := audioSender.ReadRTCP(); rtcpErr != nil {
						return
					}
				}
			}()
		}
	}

	student.mu.Lock()
	student.pc = pc
	student.pendingCandidates = nil
	student.state = "Bağlanıyor"
	student.mu.Unlock()

	pc.OnICECandidate(func(c *webrtc.ICECandidate) {
		if c == nil {
			return
		}
		init := c.ToJSON()
		student.ws.SendJSON(SignalMessage{
			Type:      "candidate",
			Candidate: &init,
		})
	})

	pc.OnICEConnectionStateChange(func(state webrtc.ICEConnectionState) {
		log.Printf("[Student %s ICE] %s", student.getName(), state.String())

		switch state {
		case webrtc.ICEConnectionStateConnected, webrtc.ICEConnectionStateCompleted:
			student.mu.Lock()
			if student.disconnectTimer != nil {
				student.disconnectTimer.Stop()
				student.disconnectTimer = nil
			}
			isCurrent := student.pc == pc
			if isCurrent {
				student.state = "İzliyor"
			}
			student.mu.Unlock()

			if isCurrent {
				h.BroadcastStudentList()
				// Request immediate keyframes so newly joined/rebooted student renders instantly
				h.SendPLI(true)
				time.AfterFunc(450*time.Millisecond, func() {
					h.SendPLI(false)
				})
				time.AfterFunc(1200*time.Millisecond, func() {
					h.SendPLI(false)
				})
			}

		case webrtc.ICEConnectionStateDisconnected:
			student.mu.Lock()
			isCurrent := student.pc == pc
			if isCurrent {
				student.state = "Yeniden bağlanıyor..."
				if student.disconnectTimer != nil {
					student.disconnectTimer.Stop()
				}
				// Grace period for brief LAN hiccups before releasing PeerConnection resources
				student.disconnectTimer = time.AfterFunc(4*time.Second, func() {
					if pc.ICEConnectionState() == webrtc.ICEConnectionStateDisconnected {
						log.Printf("[Student %s] ICE disconnected timeout, cleaning up PeerConnection", student.getName())
						h.cleanupStudentPeerConnection(student, pc)
						student.setState("Bağlantı Koptu")
						h.BroadcastStudentList()
					}
				})
			}
			student.mu.Unlock()
			if isCurrent {
				h.BroadcastStudentList()
			}

		case webrtc.ICEConnectionStateFailed, webrtc.ICEConnectionStateClosed:
			cleaned := h.cleanupStudentPeerConnection(student, pc)
			if cleaned {
				h.mu.RLock()
				live := h.broadcasting
				h.mu.RUnlock()
				if live {
					student.setState("Bağlantı Koptu")
				} else {
					student.setState("Bekliyor")
				}
				h.BroadcastStudentList()
			}
		}
	})

	offer, err := pc.CreateOffer(nil)
	if err != nil {
		log.Printf("[Student %s] CreateOffer error: %v", student.ID, err)
		h.cleanupStudentPeerConnection(student, pc)
		return
	}
	if err := pc.SetLocalDescription(offer); err != nil {
		log.Printf("[Student %s] SetLocalDescription error: %v", student.ID, err)
		h.cleanupStudentPeerConnection(student, pc)
		return
	}

	student.ws.SendJSON(SignalMessage{
		Type: "offer",
		SDP:  offer.SDP,
	})
	h.BroadcastStudentList()
}

// HandleStudentAnswer sets the student's SDP Answer and flushes queued ICE candidates.
func (h *Hub) HandleStudentAnswer(student *Student, answerSDP string) error {
	student.mu.Lock()
	pc := student.pc
	student.mu.Unlock()

	if pc == nil {
		return errors.New("no active peer connection for student")
	}

	answer := webrtc.SessionDescription{
		Type: webrtc.SDPTypeAnswer,
		SDP:  answerSDP,
	}
	if err := pc.SetRemoteDescription(answer); err != nil {
		return err
	}

	student.mu.Lock()
	queued := student.pendingCandidates
	student.pendingCandidates = nil
	student.mu.Unlock()

	for _, cand := range queued {
		if err := pc.AddICECandidate(cand); err != nil {
			log.Printf("[Student %s] Queued ICE candidate error: %v", student.ID, err)
		}
	}

	// Trigger a keyframe early as soon as handshake completes
	h.SendPLI(false)
	return nil
}

// HandleStudentCandidate adds a trickle ICE candidate to the student's PeerConnection.
func (h *Hub) HandleStudentCandidate(student *Student, candidate webrtc.ICECandidateInit) {
	student.mu.Lock()
	pc := student.pc
	if pc == nil || pc.RemoteDescription() == nil {
		student.pendingCandidates = append(student.pendingCandidates, candidate)
		student.mu.Unlock()
		return
	}
	student.mu.Unlock()

	if err := pc.AddICECandidate(candidate); err != nil {
		log.Printf("[Student %s] AddICECandidate error: %v", student.ID, err)
	}
}

// cleanupStudentPeerConnection safely closes and detaches a student's PeerConnection.
// If expectedPC is non-nil, cleanup only happens if it matches the student's current PC.
func (h *Hub) cleanupStudentPeerConnection(student *Student, expectedPC *webrtc.PeerConnection) bool {
	student.mu.Lock()
	if expectedPC != nil && student.pc != expectedPC {
		student.mu.Unlock()
		return false
	}
	if student.disconnectTimer != nil {
		student.disconnectTimer.Stop()
		student.disconnectTimer = nil
	}
	pc := student.pc
	student.pc = nil
	student.pendingCandidates = nil
	student.mu.Unlock()

	if pc != nil {
		_ = pc.Close()
		return true
	}
	return false
}

// SendPLI sends an RTCP PictureLossIndication to the teacher so the encoder
// emits an immediate keyframe (IDR) for late-joining or recovering students.
func (h *Hub) SendPLI(force bool) {
	h.mu.Lock()
	teacher := h.teacher
	ssrc := h.videoSSRC
	live := h.broadcasting
	now := time.Now()
	cooldown := 450 * time.Millisecond
	if force {
		cooldown = 150 * time.Millisecond
	}
	if !live || teacher == nil || ssrc == 0 || now.Sub(h.lastPLI) < cooldown {
		h.mu.Unlock()
		return
	}
	h.lastPLI = now
	h.mu.Unlock()

	teacher.mu.Lock()
	pc := teacher.pc
	teacher.mu.Unlock()

	if pc == nil {
		return
	}

	err := pc.WriteRTCP([]rtcp.Packet{
		&rtcp.PictureLossIndication{
			MediaSSRC: ssrc,
		},
	})
	if err != nil {
		log.Printf("[SFU] Failed to send PLI: %v", err)
	}
}
