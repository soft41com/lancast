(() => {
  'use strict';

  const RTC_CONFIG = { iceServers: [] };
  const STORAGE_NAME_KEY = 'lancast_desk_name';

  const role = document.body.dataset.role;
  if (role === 'teacher') {
    initTeacher();
  } else if (role === 'student') {
    initStudent();
  }

  /* ========================================================================
   * SHARED HELPERS
   * ======================================================================== */

  function buildWSUrl(query) {
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:';
    return `${proto}//${window.location.host}/ws?${query}`;
  }

  function escapeHtml(str) {
    return String(str)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;')
      .replace(/'/g, '&#39;');
  }

  function linkifyText(raw) {
    const escaped = escapeHtml(raw || '');
    return escaped.replace(
      /(https?:\/\/[^\s<]+)/gi,
      '<a href="$1" target="_blank" rel="noopener noreferrer">$1</a>'
    );
  }

  function formatBytes(bytes) {
    const b = Number(bytes) || 0;
    if (b < 1024) return `${b} B`;
    const units = ['KB', 'MB', 'GB'];
    let val = b / 1024;
    let idx = 0;
    while (val >= 1024 && idx < units.length - 1) {
      val /= 1024;
      idx++;
    }
    return `${val.toFixed(1)} ${units[idx]}`;
  }

  async function requestFullscreenEl(el) {
    if (el.requestFullscreen) return el.requestFullscreen();
    if (el.webkitRequestFullscreen) return el.webkitRequestFullscreen();
    if (el.mozRequestFullScreen) return el.mozRequestFullScreen();
    if (el.msRequestFullscreen) return el.msRequestFullscreen();
    throw new Error('Fullscreen API desteklenmiyor');
  }

  async function exitFullscreenDoc() {
    if (document.exitFullscreen) return document.exitFullscreen();
    if (document.webkitExitFullscreen) return document.webkitExitFullscreen();
    if (document.mozCancelFullScreen) return document.mozCancelFullScreen();
    if (document.msExitFullscreen) return document.msExitFullscreen();
  }

  function isFullscreenActive() {
    return Boolean(
      document.fullscreenElement ||
      document.webkitFullscreenElement ||
      document.mozFullScreenElement ||
      document.msFullscreenElement
    );
  }

  /* ========================================================================
   * TEACHER PANEL & LAB CONTROL CONSOLE
   * ======================================================================== */

  function initTeacher() {
    // Auth
    const authOverlay = document.getElementById('authOverlay');
    const inputAuthPin = document.getElementById('inputAuthPin');
    const btnAuthLogin = document.getElementById('btnAuthLogin');
    const authError = document.getElementById('authError');
    const btnLogout = document.getElementById('btnLogout');

    // Topbar & Tabs
    const elStatusBadge = document.getElementById('teacherStatusBadge');
    const elStatusText = document.getElementById('teacherStatusText');
    const globalCamBadge = document.getElementById('globalCamBadge');
    const globalCamText = document.getElementById('globalCamText');
    const elWsBadge = document.getElementById('wsStateBadge');
    const elWsText = document.getElementById('wsStateText');
    const tabAgentCount = document.getElementById('tabAgentCount');
    const tabFileCount = document.getElementById('tabFileCount');
    const navTabs = document.querySelectorAll('.nav-tab');
    const workspace = document.querySelector('.teacher-workspace');
    const tabPanels = {
      broadcast: document.getElementById('tab-broadcast'),
      monitor: document.getElementById('tab-monitor'),
      files: document.getElementById('tab-files'),
      messaging: document.getElementById('tab-messaging'),
      settings: document.getElementById('tab-settings')
    };

    // Tab 1: Broadcast
    const elPreview = document.getElementById('localPreview');
    const elPlaceholder = document.getElementById('previewPlaceholder');
    const elPreviewStats = document.getElementById('previewStats');
    const selResolution = document.getElementById('selectResolution');
    const selFps = document.getElementById('selectFps');
    const selBitrate = document.getElementById('selectBitrate');
    const chkAudio = document.getElementById('chkShareAudio');
    const chkLockOnBroadcast = document.getElementById('chkLockOnBroadcast');
    const inputLockBadge = document.getElementById('inputLockBadge');
    const btnToggleManualInputLock = document.getElementById('btnToggleManualInputLock');
    const btnStart = document.getElementById('btnStartShare');
    const btnStop = document.getElementById('btnStopShare');

    const inputBlackoutMsg = document.getElementById('inputBlackoutMsg');
    const btnToggleBlackout = document.getElementById('btnToggleBlackout');
    const elBlackoutBadge = document.getElementById('blackoutBadge');
    const presetChips = document.querySelectorAll('[data-preset]');

    // Tab 2: Monitor Wall
    const monitorAgentCountText = document.getElementById('monitorAgentCountText');
    const selectGridCols = document.getElementById('selectGridCols');
    const monitorEmpty = document.getElementById('monitorEmpty');
    const monitorGrid = document.getElementById('monitorGrid');
    const agentCmdExample = document.getElementById('agentCmdExample');
    const btnAllAudioLockedMute = document.getElementById('btnAllAudioLockedMute');
    const btnAllAudioLockedUnmute = document.getElementById('btnAllAudioLockedUnmute');
    const btnAllAudioFree = document.getElementById('btnAllAudioFree');
    const btnGlobalCameraToggle = document.getElementById('btnGlobalCameraToggle');
    const btnMonitorAllLock = document.getElementById('btnMonitorAllLock');
    const btnBulkActionsMenu = document.getElementById('btnBulkActionsMenu');
    const bulkActionsMenu = document.getElementById('bulkActionsMenu');
    const menuAllRestart = document.getElementById('menuAllRestart');
    const menuAllShutdown = document.getElementById('menuAllShutdown');

    // Custom Confirmation Modal
    const confirmModal = document.getElementById('confirmModal');
    const confirmModalIcon = document.getElementById('confirmModalIcon');
    const confirmModalTitle = document.getElementById('confirmModalTitle');
    const confirmModalMessage = document.getElementById('confirmModalMessage');
    const btnConfirmCancel = document.getElementById('btnConfirmCancel');
    const btnConfirmOk = document.getElementById('btnConfirmOk');

    // Tab 3: File Sharing
    const selectFileTarget = document.getElementById('selectFileTarget');
    const inputFileSubfolder = document.getElementById('inputFileSubfolder');
    const fileDropzone = document.getElementById('fileDropzone');
    const inputFilePicker = document.getElementById('inputFilePicker');
    const selectedFilesList = document.getElementById('selectedFilesList');
    const fileUploadStatus = document.getElementById('fileUploadStatus');
    const btnPushFiles = document.getElementById('btnPushFiles');
    const sharedFilesList = document.getElementById('sharedFilesList');

    // Tab 4: Messaging
    const selectMsgTarget = document.getElementById('selectMsgTarget');
    const textareaMsgBody = document.getElementById('textareaMsgBody');
    const inputMsgUrl = document.getElementById('inputMsgUrl');
    const chkOpenUrlAuto = document.getElementById('chkOpenUrlAuto');
    const btnSendMsg = document.getElementById('btnSendMsg');
    const sentMsgHistory = document.getElementById('sentMsgHistory');

    // Tab 5: Settings & OTA Agent Updater
    const chkRequireTeacherPin = document.getElementById('chkRequireTeacherPin');
    const btnThemeDark = document.getElementById('btnThemeDark');
    const btnThemeLight = document.getElementById('btnThemeLight');
    const inputNewSettingsPin = document.getElementById('inputNewSettingsPin');
    const btnSaveNewPin = document.getElementById('btnSaveNewPin');
    const settingsTeacherUrl = document.getElementById('settingsTeacherUrl');
    const settingsStudentUrl = document.getElementById('settingsStudentUrl');
    const settingsPinStatus = document.getElementById('settingsPinStatus');

    const agentUpdateCountText = document.getElementById('agentUpdateCountText');
    const selectAgentUpdateOS = document.getElementById('selectAgentUpdateOS');
    const selectAgentUpdateTarget = document.getElementById('selectAgentUpdateTarget');
    const agentUpdateDropzone = document.getElementById('agentUpdateDropzone');
    const inputAgentUpdateFile = document.getElementById('inputAgentUpdateFile');
    const agentUpdateFileLabel = document.getElementById('agentUpdateFileLabel');
    const agentUpdateHint = document.getElementById('agentUpdateHint');
    const btnPushAgentUpdate = document.getElementById('btnPushAgentUpdate');
    const agentUpdateStatusBox = document.getElementById('agentUpdateStatusBox');
    const agentUpdateStatusName = document.getElementById('agentUpdateStatusName');
    const agentUpdateStatusMeta = document.getElementById('agentUpdateStatusMeta');
    const agentUpdateProgressBadge = document.getElementById('agentUpdateProgressBadge');

    const deepFreezeCountText = document.getElementById('deepFreezeCountText');
    const btnDeepFreezePassive = document.getElementById('btnDeepFreezePassive');
    const btnDeepFreezeActive = document.getElementById('btnDeepFreezeActive');
    const deepFreezeStatusBox = document.getElementById('deepFreezeStatusBox');
    const deepFreezeStatusName = document.getElementById('deepFreezeStatusName');
    const deepFreezeStatusMeta = document.getElementById('deepFreezeStatusMeta');
    const deepFreezeProgressBadge = document.getElementById('deepFreezeProgressBadge');
    const deepFreezeErrorList = document.getElementById('deepFreezeErrorList');

    // Remote Control Modal
    const remoteModal = document.getElementById('remoteModal');
    const remoteTargetName = document.getElementById('remoteTargetName');
    const remoteTargetMeta = document.getElementById('remoteTargetMeta');
    const remoteLockIndicator = document.getElementById('remoteLockIndicator');
    const btnRemoteToggleControl = document.getElementById('btnRemoteToggleControl');
    const btnRemoteFullscreen = document.getElementById('btnRemoteFullscreen');
    const btnRemoteClose = document.getElementById('btnRemoteClose');
    const remoteScreenBody = document.getElementById('remoteScreenBody');
    const remoteLoadingText = document.getElementById('remoteLoadingText');
    const remoteScreenImg = document.getElementById('remoteScreenImg');

    const elToast = document.getElementById('toast');

    let authenticated = false;
    let requireTeacherPin = false;
    let isLocalhostClient = true;
    let activeTab = 'broadcast';
    let ws = null;
    let reconnectDelay = 1000;
    let reconnectTimer = null;

    // Broadcast & Classroom policy state
    let pc = null;
    let localStream = null;
    let videoSender = null;
    let pendingCandidates = [];
    let isBroadcasting = false;
    let blackoutActive = false;
    let globalCameraBlocked = true; // default: camera blocked classroom-wide
    let globalAudioMode = 'locked_mute'; // default: muted & locked classroom-wide
    let inputLockedActive = false;
    let currentStudentUrl = '';

    // Lab agents, files & messages state
    const SENT_MSG_STORAGE_KEY = 'lancast_sent_messages';
    let agentsMap = new Map();
    let viewersList = [];
    let thumbCache = new Map();
    let sentMessages = [];
    try {
      const raw = localStorage.getItem(SENT_MSG_STORAGE_KEY);
      if (raw) {
        const parsed = JSON.parse(raw);
        if (Array.isArray(parsed)) sentMessages = parsed.slice(0, 25);
      }
    } catch {}
    let pendingUploadFiles = [];
    let selectedAgentUpdateFile = null;

    // Remote control state
    let remoteAgentId = null;
    let remoteControlEnabled = true;
    let lastMouseMoveTs = 0;

    let toastTimer = null;
    let confirmResolver = null;

    function showToast(text) {
      elToast.textContent = text;
      elToast.classList.add('show');
      clearTimeout(toastTimer);
      toastTimer = setTimeout(() => elToast.classList.remove('show'), 3200);
    }

    function showConfirmModal({ title, message, confirmText = 'Onayla', cancelText = 'Vazgeç', variant = 'danger' }) {
      if (confirmResolver) {
        confirmResolver(false);
        confirmResolver = null;
      }
      confirmModalTitle.textContent = title || 'İşlemi Onayla';
      confirmModalMessage.textContent = message || '';
      btnConfirmOk.textContent = confirmText;
      btnConfirmCancel.textContent = cancelText;

      if (variant === 'warn') {
        confirmModalIcon.className = 'confirm-icon warn';
        btnConfirmOk.className = 'btn btn-warning active';
      } else {
        confirmModalIcon.className = 'confirm-icon';
        btnConfirmOk.className = 'btn btn-danger';
      }

      confirmModal.classList.remove('hidden');
      setTimeout(() => btnConfirmCancel.focus(), 30);

      return new Promise((resolve) => {
        confirmResolver = resolve;
      });
    }

    function finishConfirmModal(result) {
      confirmModal.classList.add('hidden');
      if (confirmResolver) {
        const res = confirmResolver;
        confirmResolver = null;
        res(result);
      }
    }

    btnConfirmOk.addEventListener('click', () => finishConfirmModal(true));
    btnConfirmCancel.addEventListener('click', () => finishConfirmModal(false));
    confirmModal.addEventListener('click', (e) => {
      if (e.target === confirmModal) finishConfirmModal(false);
    });

    function closeAllDropdowns(exceptMenu) {
      document.querySelectorAll('.dropdown-menu').forEach((menu) => {
        if (menu !== exceptMenu) menu.classList.add('hidden');
      });
    }

    document.addEventListener('click', (e) => {
      if (!e.target.closest('.dropdown')) {
        closeAllDropdowns(null);
      }
    });

    document.addEventListener('keydown', (e) => {
      if (e.key === 'Escape') {
        if (!confirmModal.classList.contains('hidden')) {
          finishConfirmModal(false);
        } else {
          closeAllDropdowns(null);
        }
      }
    });

    function sendWS(payload) {
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify(payload));
        return true;
      }
      return false;
    }

    /* ---------------- Authentication ---------------- */

    function syncAuthSettingsUI(reqPin) {
      requireTeacherPin = Boolean(reqPin);
      if (chkRequireTeacherPin) chkRequireTeacherPin.checked = requireTeacherPin;
      if (settingsPinStatus) {
        settingsPinStatus.textContent = requireTeacherPin
          ? 'Açık (Her açılışta PIN sorulur)'
          : 'Kapalı (localhost şifresiz)';
      }
      // Show Çıkış button when PIN login is active or when accessing from a non-localhost PC
      if (btnLogout) {
        btnLogout.classList.toggle('hidden', !requireTeacherPin && isLocalhostClient);
      }
    }

    async function checkAuthAndStart() {
      try {
        const res = await fetch('/api/auth', { cache: 'no-store' });
        const data = await res.json();
        if (data) {
          isLocalhostClient = data.isLocalhost !== false;
          syncAuthSettingsUI(data.requireTeacherPin);
          if (data.authenticated) {
            authenticated = true;
            authOverlay.classList.add('hidden');
            connectWS();
            return;
          }
        }
      } catch {}
      authenticated = false;
      authOverlay.classList.remove('hidden');
      setTimeout(() => inputAuthPin.focus(), 50);
    }

    async function submitLogin() {
      const pin = inputAuthPin.value.trim();
      authError.classList.add('hidden');
      btnAuthLogin.disabled = true;
      try {
        const res = await fetch('/api/login', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ pin })
        });
        const data = await res.json();
        if (!res.ok || !data.ok) {
          authError.textContent = (data && data.error) || 'Hatalı PIN / şifre';
          authError.classList.remove('hidden');
          inputAuthPin.select();
          return;
        }
        authenticated = true;
        inputAuthPin.value = '';
        authOverlay.classList.add('hidden');
        connectWS();
      } catch {
        authError.textContent = 'Sunucuya erişilemedi';
        authError.classList.remove('hidden');
      } finally {
        btnAuthLogin.disabled = false;
      }
    }

    btnAuthLogin.addEventListener('click', submitLogin);
    inputAuthPin.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') submitLogin();
    });

    btnLogout.addEventListener('click', async () => {
      stopSharing();
      closeRemoteModal();
      try { await fetch('/api/logout', { method: 'POST' }); } catch {}
      authenticated = false;
      if (ws) {
        ws.onclose = null;
        ws.close();
        ws = null;
      }
      authOverlay.classList.remove('hidden');
      setTimeout(() => inputAuthPin.focus(), 50);
    });

    /* ---------------- Tabs ---------------- */

    function switchTab(tabName) {
      activeTab = tabName;
      navTabs.forEach((btn) => {
        btn.classList.toggle('active', btn.dataset.tab === tabName);
      });
      Object.entries(tabPanels).forEach(([key, el]) => {
        if (el) el.classList.toggle('hidden', key !== tabName);
      });
      if (workspace) workspace.scrollTop = 0;
      sendWS({ type: 'set_monitoring', active: tabName === 'monitor' });
    }

    navTabs.forEach((btn) => {
      btn.addEventListener('click', () => switchTab(btn.dataset.tab));
    });

    selectGridCols.addEventListener('change', () => {
      monitorGrid.className = `monitor-grid cols-${selectGridCols.value}`;
    });

    /* ---------------- Global Policies UI ---------------- */

    function updateGlobalCameraUI(blocked) {
      globalCameraBlocked = Boolean(blocked);
      if (globalCameraBlocked) {
        globalCamBadge.className = 'badge danger';
        globalCamText.textContent = 'Kamera: Kapalı';
        btnGlobalCameraToggle.textContent = 'Kamera: KAPALI (İzin Ver)';
        btnGlobalCameraToggle.className = 'btn btn-danger-soft btn-xs active';
      } else {
        globalCamBadge.className = 'badge live';
        globalCamText.textContent = 'Kamera: Açık';
        btnGlobalCameraToggle.textContent = 'Kamera: AÇIK (Kapat)';
        btnGlobalCameraToggle.className = 'btn btn-success btn-xs active';
      }
    }

    function updateGlobalAudioUI(mode) {
      globalAudioMode = mode || 'free';
      btnAllAudioLockedMute.classList.toggle('active', globalAudioMode === 'locked_mute');
      btnAllAudioLockedUnmute.classList.toggle('active', globalAudioMode === 'locked_unmute');
      btnAllAudioFree.classList.toggle('active', globalAudioMode === 'free');
    }

    function updateInputLockUI(locked, lockOnBroadcast) {
      inputLockedActive = Boolean(locked);
      if (typeof lockOnBroadcast === 'boolean') {
        chkLockOnBroadcast.checked = lockOnBroadcast;
      }
      inputLockBadge.classList.toggle('hidden', !inputLockedActive);
      btnToggleManualInputLock.textContent = inputLockedActive ? 'Klavye/Fare Kilidini Aç' : 'Klavye/Fare Kilitle';
      btnToggleManualInputLock.classList.toggle('active', inputLockedActive);
      if (btnMonitorAllLock) {
        btnMonitorAllLock.innerHTML = inputLockedActive ? '&#128275; Tüm Kilitleri Aç' : '&#128274; Tümünü Kilitle';
        btnMonitorAllLock.classList.toggle('active', inputLockedActive);
      }
    }

    /* ---------------- Broadcast & Viewers UI ---------------- */

    function updateBroadcastUI(live) {
      isBroadcasting = live;
      if (live) {
        elStatusBadge.className = 'badge live';
        elStatusText.textContent = 'CANLI YAYIN';
        btnStart.classList.add('hidden');
        btnStop.classList.remove('hidden');
        elPlaceholder.classList.add('hidden');
        selResolution.disabled = true;
        selFps.disabled = true;
        chkAudio.disabled = true;
      } else {
        elStatusBadge.className = 'badge';
        elStatusText.textContent = 'HAZIR';
        btnStart.classList.remove('hidden');
        btnStop.classList.add('hidden');
        elPlaceholder.classList.remove('hidden');
        elPreviewStats.classList.add('hidden');
        selResolution.disabled = false;
        selFps.disabled = false;
        chkAudio.disabled = false;
      }
    }

    function updateBlackoutUI(active, message) {
      blackoutActive = Boolean(active);
      if (typeof message === 'string' && message.trim() !== '') {
        inputBlackoutMsg.value = message;
      }
      if (blackoutActive) {
        btnToggleBlackout.textContent = 'Karartmayı Kaldır';
        btnToggleBlackout.classList.add('active');
        elBlackoutBadge.className = 'badge warn';
      } else {
        btnToggleBlackout.textContent = 'Ekranları Karart';
        btnToggleBlackout.classList.remove('active');
        elBlackoutBadge.className = 'badge hidden';
      }
    }

    function updatePreviewStats() {
      if (!localStream) return;
      const vTrack = localStream.getVideoTracks()[0];
      if (!vTrack) return;
      const settings = vTrack.getSettings ? vTrack.getSettings() : {};
      const w = settings.width || '?';
      const h = settings.height || '?';
      const fps = settings.frameRate ? Math.round(settings.frameRate) : selFps.value;
      const mbps = selBitrate.value;
      const hasAudio = localStream.getAudioTracks().length > 0 ? ' • Ses Açık' : '';
      elPreviewStats.textContent = `${w}×${h} @ ${fps} FPS • ${mbps} Mbps${hasAudio}`;
      elPreviewStats.classList.remove('hidden');
    }

    function renderStudentList(data) {
      viewersList = (data && data.students) || [];
      refreshTargetDropdowns();
    }

    /* ---------------- Monitoring Grid & Agents UI ---------------- */

    function renderAgentsGrid(agents) {
      // Natural Turkish alphabetical sort by computer name (e.g., PC-1, PC-2, ..., PC-10)
      const sortedAgents = [...agents].sort((a, b) => {
        const cmp = (a.name || '').localeCompare(b.name || '', 'tr', { numeric: true, sensitivity: 'base' });
        if (cmp !== 0) return cmp;
        return (a.id || '').localeCompare(b.id || '');
      });

      agentsMap.clear();
      for (const a of sortedAgents) {
        agentsMap.set(a.id, a);
      }

      tabAgentCount.textContent = String(sortedAgents.length);
      monitorAgentCountText.textContent = `${sortedAgents.length} Bilgisayar Bağlı`;
      if (agentUpdateCountText) {
        agentUpdateCountText.textContent = `${sortedAgents.length} Bağlı Ajan`;
      }
      if (deepFreezeCountText) {
        const winCount = sortedAgents.filter((a) => (a.os || '').toLowerCase() === 'windows').length;
        deepFreezeCountText.textContent = `${winCount} Windows PC`;
      }

      if (sortedAgents.length === 0) {
        monitorEmpty.classList.remove('hidden');
        monitorGrid.classList.add('hidden');
        monitorGrid.innerHTML = '';
        refreshTargetDropdowns();
        return;
      }

      monitorEmpty.classList.add('hidden');
      monitorGrid.classList.remove('hidden');

      const activeIds = new Set(sortedAgents.map((a) => a.id));
      Array.from(monitorGrid.children).forEach((card) => {
        if (!activeIds.has(card.dataset.agentId)) {
          card.remove();
          thumbCache.delete(card.dataset.agentId);
        }
      });

      for (const a of sortedAgents) {
        let card = monitorGrid.querySelector(`[data-agent-id="${a.id}"]`);
        const osLabel = a.os === 'windows' ? 'WIN' : a.os === 'linux' ? 'LINUX' : (a.os || '?').toUpperCase();

        if (!card) {
          card = document.createElement('div');
          card.className = 'agent-card';
          card.dataset.agentId = a.id;
          card.innerHTML = `
            <div class="agent-card-header">
              <div class="agent-title-group">
                <div class="agent-name"></div>
                <div class="agent-sub"></div>
              </div>
              <div class="agent-header-badges">
                <span class="audio-status-icon" data-audio-icon title="Ses Durumu"></span>
                <span class="os-tag"></span>
              </div>
            </div>
            <div class="agent-screen-wrap" data-action="remote">
              <div class="agent-screen-placeholder">Ekran görüntüsü bekleniyor...</div>
              <img class="hidden" alt="Öğrenci Ekranı">
              <div class="agent-lock-overlay hidden">
                <div class="agent-lock-icon" aria-hidden="true">
                  <svg width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round">
                    <rect x="4" y="11" width="16" height="10" rx="2"></rect>
                    <path d="M8 11V7a4 4 0 0 1 8 0v4"></path>
                  </svg>
                </div>
                <span class="agent-lock-label">KİLİTLİ</span>
              </div>
              <div class="agent-screen-hover">
                <span class="btn btn-primary btn-sm">Bağlan &amp; Kontrol Et</span>
              </div>
            </div>
            <div class="agent-actions">
              <button class="btn btn-primary btn-xs" data-action="remote" type="button">Bağlan</button>
              <button class="btn btn-secondary btn-xs" data-action="message" type="button">Mesaj</button>
              <div class="dropdown drop-up">
                <button class="btn btn-secondary btn-xs" data-action="toggle-menu" data-audio-btn type="button">Ses &#9662;</button>
                <div class="dropdown-menu hidden">
                  <button class="dropdown-item warn" data-action="set-audio" data-audio-mode="locked_mute" type="button"><span>&#128263;</span><span>Sesi Kıs (Kilitli)</span></button>
                  <button class="dropdown-item" data-action="set-audio" data-audio-mode="locked_unmute" type="button"><span>&#128266;</span><span>Sesi Aç (Kilitli)</span></button>
                  <button class="dropdown-item" data-action="set-audio" data-audio-mode="free" type="button"><span>&#127899;</span><span>Öğrenciye Bırak</span></button>
                </div>
              </div>
              <div class="dropdown drop-up">
                <button class="btn btn-secondary btn-xs" data-action="toggle-menu" type="button">İşlemler &#9662;</button>
                <div class="dropdown-menu hidden">
                  <button class="dropdown-item warn" data-action="toggle-lock" type="button"></button>
                  <div class="dropdown-divider"></div>
                  <button class="dropdown-item warn" data-action="restart" type="button"><span>&#8635;</span><span>Yeniden Başlat</span></button>
                  <button class="dropdown-item danger" data-action="shutdown" type="button"><span>&#9211;</span><span>Kapat</span></button>
                </div>
              </div>
            </div>
          `;
          monitorGrid.appendChild(card);

          card.addEventListener('click', async (ev) => {
            const btn = ev.target.closest('[data-action]');
            if (!btn) return;
            const action = btn.dataset.action;
            const currentAgent = agentsMap.get(a.id);
            if (!currentAgent) return;

            if (action === 'toggle-menu') {
              ev.stopPropagation();
              const menu = btn.parentElement.querySelector('.dropdown-menu');
              const willOpen = menu.classList.contains('hidden');
              closeAllDropdowns(menu);
              menu.classList.toggle('hidden', !willOpen);
              return;
            }

            closeAllDropdowns(null);

            if (action === 'remote') {
              openRemoteModal(currentAgent.id);
            } else if (action === 'message') {
              switchTab('messaging');
              selectMsgTarget.value = currentAgent.id;
              textareaMsgBody.focus();
            } else if (action === 'set-audio') {
              const mode = btn.dataset.audioMode || 'free';
              sendWS({ type: 'audio_cmd', targetId: currentAgent.id, audioMode: mode });
            } else if (action === 'toggle-lock') {
              const nextLock = !currentAgent.inputLocked;
              sendWS({ type: 'input_lock_cmd', targetId: currentAgent.id, locked: nextLock });
              showToast(nextLock
                ? `${currentAgent.name} kilitlendi (klavye ve fare kapalı)`
                : `${currentAgent.name} kilidi açıldı`);
            } else if (action === 'restart') {
              const ok = await showConfirmModal({
                title: 'Bilgisayarı Yeniden Başlat',
                message: `"${currentAgent.name}" (${currentAgent.ip}) bilgisayarını yeniden başlatmak istediğinize emin misiniz?`,
                confirmText: 'Yeniden Başlat',
                variant: 'warn'
              });
              if (ok) {
                sendWS({ type: 'power_cmd', targetId: currentAgent.id, action: 'restart' });
                showToast(`${currentAgent.name} yeniden başlatılıyor...`);
              }
            } else if (action === 'shutdown') {
              const ok = await showConfirmModal({
                title: 'Bilgisayarı Kapat',
                message: `"${currentAgent.name}" (${currentAgent.ip}) bilgisayarını KAPATMAK istediğinize emin misiniz?`,
                confirmText: 'Bilgisayarı Kapat',
                variant: 'danger'
              });
              if (ok) {
                sendWS({ type: 'power_cmd', targetId: currentAgent.id, action: 'shutdown' });
                showToast(`${currentAgent.name} kapatılıyor...`);
              }
            }
          });
        }

        // Keep DOM order strictly sorted alphabetically without recreating <img>
        monitorGrid.appendChild(card);

        card.classList.toggle('is-locked', Boolean(a.inputLocked));
        const lockOverlay = card.querySelector('.agent-lock-overlay');
        if (lockOverlay) lockOverlay.classList.toggle('hidden', !a.inputLocked);

        const lockMenuBtn = card.querySelector('[data-action="toggle-lock"]');
        if (lockMenuBtn) {
          lockMenuBtn.innerHTML = a.inputLocked
            ? '<span>&#128275;</span><span>Kilidi Aç</span>'
            : '<span>&#128274;</span><span>Kilitle</span>';
        }

        card.querySelector('.agent-name').textContent = a.name;
        const resInfo = a.screenWidth > 0 ? ` • ${a.screenWidth}×${a.screenHeight}` : '';
        card.querySelector('.agent-sub').textContent = `${a.ip}${resInfo}`;
        card.querySelector('.os-tag').textContent = osLabel;

        const curAudioMode = a.audioMode || 'free';
        const audioIcon = card.querySelector('[data-audio-icon]');
        if (audioIcon) {
          if (curAudioMode === 'locked_mute') {
            audioIcon.className = 'audio-status-icon muted';
            audioIcon.title = 'Ses Kısık (Kilitli)';
            audioIcon.innerHTML = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon><line x1="23" y1="9" x2="17" y2="15"></line><line x1="17" y1="9" x2="23" y2="15"></line></svg>';
          } else if (curAudioMode === 'locked_unmute') {
            audioIcon.className = 'audio-status-icon unmuted';
            audioIcon.title = 'Ses Açık (Kilitli)';
            audioIcon.innerHTML = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon><path d="M15.54 8.46a5 5 0 0 1 0 7.07"></path><path d="M19.07 4.93a10 10 0 0 1 0 14.14"></path></svg>';
          } else {
            audioIcon.className = 'audio-status-icon';
            audioIcon.title = 'Ses Öğrenci Kullanımında';
            audioIcon.innerHTML = '<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><polygon points="11 5 6 9 2 9 2 15 6 15 11 19 11 5"></polygon><path d="M15.54 8.46a5 5 0 0 1 0 7.07"></path></svg>';
          }
        }

        const audioBtn = card.querySelector('[data-audio-btn]');
        if (audioBtn) {
          if (curAudioMode === 'locked_mute') {
            audioBtn.className = 'btn btn-warning btn-xs active';
            audioBtn.innerHTML = '&#128263; Ses &#9662;';
          } else if (curAudioMode === 'locked_unmute') {
            audioBtn.className = 'btn btn-success btn-xs active';
            audioBtn.innerHTML = '&#128266; Ses &#9662;';
          } else {
            audioBtn.className = 'btn btn-secondary btn-xs';
            audioBtn.innerHTML = 'Ses &#9662;';
          }
        }
        card.querySelectorAll('[data-action="set-audio"]').forEach((optBtn) => {
          optBtn.classList.toggle('selected', optBtn.dataset.audioMode === curAudioMode);
        });

        const cached = thumbCache.get(a.id);
        if (cached) applyThumbnailToCard(card, cached);
      }

      if (remoteAgentId && agentsMap.has(remoteAgentId)) {
        updateRemoteHeaderButtons(agentsMap.get(remoteAgentId));
      }
      refreshTargetDropdowns();
    }

    function applyThumbnailToCard(card, dataUrl) {
      const img = card.querySelector('.agent-screen-wrap img');
      const ph = card.querySelector('.agent-screen-placeholder');
      if (img) {
        img.src = dataUrl;
        img.classList.remove('hidden');
      }
      if (ph) ph.classList.add('hidden');
    }

    function refreshTargetDropdowns() {
      // Messaging target dropdown (Agents + Browser viewers)
      const prevMsg = selectMsgTarget.value;
      const msgOpts = ['<option value="all">Tüm Sınıf (Bağlı Tüm Tarayıcılar &amp; Ajanlar)</option>'];
      if (agentsMap.size > 0) {
        msgOpts.push('<optgroup label="Öğrenci Bilgisayarları (Ajan)">');
        for (const a of agentsMap.values()) {
          msgOpts.push(`<option value="${escapeHtml(a.id)}">${escapeHtml(a.name)} (${escapeHtml(a.ip)})</option>`);
        }
        msgOpts.push('</optgroup>');
      }
      if (viewersList.length > 0) {
        msgOpts.push('<optgroup label="Tarayıcı İzleyicileri">');
        for (const s of viewersList) {
          msgOpts.push(`<option value="${escapeHtml(s.id)}">${escapeHtml(s.name)} (${escapeHtml(s.ip)})</option>`);
        }
        msgOpts.push('</optgroup>');
      }
      selectMsgTarget.innerHTML = msgOpts.join('');
      if ([...selectMsgTarget.options].some((o) => o.value === prevMsg)) {
        selectMsgTarget.value = prevMsg;
      }

      // File Sharing target dropdown (Agents)
      const prevFile = selectFileTarget.value;
      const fileOpts = ['<option value="all">Tüm Öğrenci Bilgisayarları (Masaüstüne)</option>'];
      for (const a of agentsMap.values()) {
        fileOpts.push(`<option value="${escapeHtml(a.id)}">${escapeHtml(a.name)} (${escapeHtml(a.ip)})</option>`);
      }
      selectFileTarget.innerHTML = fileOpts.join('');
      if ([...selectFileTarget.options].some((o) => o.value === prevFile)) {
        selectFileTarget.value = prevFile;
      }

      // OTA Agent Update target dropdown (with OS & Version info)
      if (selectAgentUpdateTarget) {
        const prevUpd = selectAgentUpdateTarget.value;
        const updOpts = ['<option value="all">Bağlı Tüm Uygun Bilgisayarlar</option>'];
        for (const a of agentsMap.values()) {
          const osTag = (a.os || '?').toUpperCase();
          const verTag = a.version ? ` • v${a.version}` : ' • eski sürüm';
          updOpts.push(`<option value="${escapeHtml(a.id)}">${escapeHtml(a.name)} (${escapeHtml(osTag)}${escapeHtml(verTag)})</option>`);
        }
        selectAgentUpdateTarget.innerHTML = updOpts.join('');
        if ([...selectAgentUpdateTarget.options].some((o) => o.value === prevUpd)) {
          selectAgentUpdateTarget.value = prevUpd;
        }
      }
    }

    /* ---------------- File Sharing Tab ---------------- */

    function renderPendingUploadFiles() {
      if (pendingUploadFiles.length === 0) {
        selectedFilesList.classList.add('hidden');
        selectedFilesList.innerHTML = '';
        fileUploadStatus.textContent = 'Dosya seçilmedi.';
        btnPushFiles.disabled = true;
        return;
      }

      const totalSize = pendingUploadFiles.reduce((acc, f) => acc + f.size, 0);
      selectedFilesList.classList.remove('hidden');
      selectedFilesList.innerHTML = pendingUploadFiles.map((f, idx) => `
        <div class="selected-file-row">
          <span>${escapeHtml(f.name)} <span class="hint-text">(${formatBytes(f.size)})</span></span>
          <button class="btn btn-secondary btn-xs" data-remove-file="${idx}" type="button">Kaldır</button>
        </div>
      `).join('');
      fileUploadStatus.textContent = `${pendingUploadFiles.length} dosya seçildi (${formatBytes(totalSize)})`;
      btnPushFiles.disabled = false;
    }

    function addUploadFiles(fileList) {
      for (const f of Array.from(fileList || [])) {
        pendingUploadFiles.push(f);
      }
      renderPendingUploadFiles();
    }

    fileDropzone.addEventListener('click', () => inputFilePicker.click());
    inputFilePicker.addEventListener('change', () => {
      addUploadFiles(inputFilePicker.files);
      inputFilePicker.value = '';
    });

    fileDropzone.addEventListener('dragover', (e) => {
      e.preventDefault();
      fileDropzone.classList.add('dragover');
    });
    fileDropzone.addEventListener('dragleave', () => fileDropzone.classList.remove('dragover'));
    fileDropzone.addEventListener('drop', (e) => {
      e.preventDefault();
      fileDropzone.classList.remove('dragover');
      if (e.dataTransfer && e.dataTransfer.files) {
        addUploadFiles(e.dataTransfer.files);
      }
    });

    selectedFilesList.addEventListener('click', (e) => {
      const btn = e.target.closest('[data-remove-file]');
      if (!btn) return;
      const idx = Number(btn.dataset.removeFile);
      pendingUploadFiles.splice(idx, 1);
      renderPendingUploadFiles();
    });

    btnPushFiles.addEventListener('click', async () => {
      if (pendingUploadFiles.length === 0) return;

      const form = new FormData();
      form.append('targetId', selectFileTarget.value || 'all');
      form.append('subfolder', inputFileSubfolder.value.trim());
      for (const f of pendingUploadFiles) {
        form.append('file', f, f.name);
      }

      btnPushFiles.disabled = true;
      fileUploadStatus.textContent = 'Dosyalar yükleniyor ve öğrenci masaüstlerine gönderiliyor...';

      try {
        const res = await fetch('/api/files/push', {
          method: 'POST',
          body: form
        });
        if (!res.ok) {
          const errText = await res.text();
          throw new Error(errText || `HTTP ${res.status}`);
        }
        pendingUploadFiles = [];
        renderPendingUploadFiles();
        showToast('Dosyalar öğrenci masaüstlerine gönderildi');
      } catch (err) {
        showToast('Dosya gönderme hatası: ' + err.message);
        fileUploadStatus.textContent = 'Hata: ' + err.message;
        btnPushFiles.disabled = false;
      }
    });

    function renderSharedFiles(files) {
      const list = Array.isArray(files) ? files : [];
      tabFileCount.textContent = String(list.length);

      if (list.length === 0) {
        sharedFilesList.innerHTML = '<div class="empty-list">Henüz paylaşılan dosya yok.</div>';
        return;
      }

      sharedFilesList.innerHTML = list.map((f) => {
        const folderLabel = f.subfolder ? `Masaüstü\\${escapeHtml(f.subfolder)}` : 'Masaüstü';
        const deliveryClass = f.totalTargets > 0 && f.successCount >= f.totalTargets ? 'live' : 'info';
        const failBadge = f.failedCount > 0 ? `<span class="badge danger">${f.failedCount} Hata</span>` : '';
        return `
          <div class="shared-file-card">
            <div class="shared-file-top">
              <div>
                <div class="shared-file-name">${escapeHtml(f.fileName)}</div>
                <div class="hint-text">${formatBytes(f.size)} • ${folderLabel} • ${escapeHtml(f.sentAt)}</div>
              </div>
              <div style="display:flex; gap:6px; flex-wrap:wrap;">
                <span class="badge ${deliveryClass}">${f.successCount}/${f.totalTargets} Masaüstüne Kaydedildi</span>
                ${failBadge}
              </div>
            </div>
            <div class="shared-file-footer">
              <a href="/api/files/${encodeURIComponent(f.id)}" target="_blank" rel="noopener noreferrer" style="font-size:0.8rem;">İndir</a>
              <div style="display:flex; gap:6px;">
                <button class="btn btn-secondary btn-xs" data-file-resend="${escapeHtml(f.id)}" type="button">Tekrar Gönder</button>
                <button class="btn btn-danger-soft btn-xs" data-file-delete="${escapeHtml(f.id)}" type="button">Sil</button>
              </div>
            </div>
          </div>`;
      }).join('');
    }

    sharedFilesList.addEventListener('click', async (e) => {
      const resendBtn = e.target.closest('[data-file-resend]');
      if (resendBtn) {
        const id = resendBtn.dataset.fileResend;
        const target = encodeURIComponent(selectFileTarget.value || 'all');
        try {
          const res = await fetch(`/api/files/${encodeURIComponent(id)}/resend?targetId=${target}`, { method: 'POST' });
          if (res.ok) showToast('Dosya öğrenci masaüstlerine tekrar gönderildi');
        } catch {}
        return;
      }
      const delBtn = e.target.closest('[data-file-delete]');
      if (delBtn) {
        const id = delBtn.dataset.fileDelete;
        const ok = await showConfirmModal({
          title: 'Paylaşılan Dosyayı Sil',
          message: 'Bu dosyayı sunucudaki paylaşım listesinden silmek istediğinize emin misiniz?',
          confirmText: 'Sil',
          variant: 'danger'
        });
        if (!ok) return;
        try {
          const res = await fetch(`/api/files/${encodeURIComponent(id)}`, { method: 'DELETE' });
          if (res.ok) showToast('Paylaşılan dosya listeden silindi');
        } catch {}
      }
    });

    /* ---------------- Remote Control Modal ---------------- */

    function updateRemoteHeaderButtons(agent) {
      if (!agent) return;
      remoteTargetName.textContent = `${agent.name} (${agent.ip})`;
      const res = agent.screenWidth > 0 ? `${agent.screenWidth}×${agent.screenHeight}` : 'Bağlı';
      remoteTargetMeta.innerHTML = `<span class="dot"></span><span>${escapeHtml(res)}</span>`;
    }

    function updateRemoteControlButton() {
      if (remoteControlEnabled) {
        btnRemoteToggleControl.textContent = 'Kontrol: AÇIK (Fare & Klavye)';
        btnRemoteToggleControl.classList.add('active');
        remoteScreenImg.classList.add('controlling');
        remoteLockIndicator.classList.remove('hidden');
      } else {
        btnRemoteToggleControl.textContent = 'Sadece İzleme Modu';
        btnRemoteToggleControl.classList.remove('active');
        remoteScreenImg.classList.remove('controlling');
        remoteLockIndicator.classList.add('hidden');
      }
    }

    function openRemoteModal(agentId) {
      const agent = agentsMap.get(agentId);
      if (!agent) return;
      remoteAgentId = agentId;
      remoteControlEnabled = true;
      updateRemoteHeaderButtons(agent);
      updateRemoteControlButton();

      const cached = thumbCache.get(agentId);
      if (cached) {
        remoteScreenImg.src = cached;
        remoteScreenImg.classList.remove('hidden');
        remoteLoadingText.classList.add('hidden');
      } else {
        remoteScreenImg.classList.add('hidden');
        remoteLoadingText.classList.remove('hidden');
      }

      remoteModal.classList.remove('hidden');
      sendWS({ type: 'start_remote', targetId: agentId });
      setTimeout(() => remoteScreenBody.focus(), 60);
    }

    function closeRemoteModal() {
      if (!remoteAgentId) return;
      if (isFullscreenActive()) exitFullscreenDoc().catch(() => {});
      sendWS({ type: 'stop_remote' });
      remoteAgentId = null;
      remoteModal.classList.add('hidden');
    }

    // Compute exact normalized (0..1, 0..1) coordinates inside the object-fit:contain image
    function getNormalizedCoords(ev) {
      const rect = remoteScreenImg.getBoundingClientRect();
      if (rect.width <= 0 || rect.height <= 0) return null;
      const natW = remoteScreenImg.naturalWidth || rect.width;
      const natH = remoteScreenImg.naturalHeight || rect.height;
      const imgAspect = natW / natH;
      const boxAspect = rect.width / rect.height;

      let renderW, renderH, offsetX, offsetY;
      if (boxAspect > imgAspect) {
        renderH = rect.height;
        renderW = renderH * imgAspect;
        offsetX = (rect.width - renderW) / 2;
        offsetY = 0;
      } else {
        renderW = rect.width;
        renderH = renderW / imgAspect;
        offsetX = 0;
        offsetY = (rect.height - renderH) / 2;
      }

      const x = (ev.clientX - rect.left - offsetX) / renderW;
      const y = (ev.clientY - rect.top - offsetY) / renderH;
      if (x < 0 || x > 1 || y < 0 || y > 1) return null;
      return { x, y };
    }

    function mapMouseButton(btn) {
      if (btn === 2) return 'right';
      if (btn === 1) return 'middle';
      return 'left';
    }

    remoteScreenImg.addEventListener('contextmenu', (e) => {
      if (remoteControlEnabled) e.preventDefault();
    });

    remoteScreenImg.addEventListener('mousemove', (e) => {
      if (!remoteAgentId || !remoteControlEnabled) return;
      const now = performance.now();
      if (now - lastMouseMoveTs < 35) return;
      lastMouseMoveTs = now;
      const pt = getNormalizedCoords(e);
      if (!pt) return;
      sendWS({ type: 'remote_input', targetId: remoteAgentId, input: { kind: 'move', x: pt.x, y: pt.y } });
    });

    remoteScreenImg.addEventListener('mousedown', (e) => {
      if (!remoteAgentId || !remoteControlEnabled) return;
      e.preventDefault();
      remoteScreenBody.focus();
      const pt = getNormalizedCoords(e);
      if (!pt) return;
      sendWS({
        type: 'remote_input',
        targetId: remoteAgentId,
        input: { kind: 'mousedown', x: pt.x, y: pt.y, button: mapMouseButton(e.button) }
      });
    });

    remoteScreenImg.addEventListener('mouseup', (e) => {
      if (!remoteAgentId || !remoteControlEnabled) return;
      e.preventDefault();
      const pt = getNormalizedCoords(e);
      if (!pt) return;
      sendWS({
        type: 'remote_input',
        targetId: remoteAgentId,
        input: { kind: 'mouseup', x: pt.x, y: pt.y, button: mapMouseButton(e.button) }
      });
    });

    remoteScreenImg.addEventListener('wheel', (e) => {
      if (!remoteAgentId || !remoteControlEnabled) return;
      e.preventDefault();
      const deltaY = e.deltaY > 0 ? 120 : -120;
      sendWS({ type: 'remote_input', targetId: remoteAgentId, input: { kind: 'wheel', deltaY } });
    }, { passive: false });

    remoteScreenBody.addEventListener('keydown', (e) => {
      if (!remoteAgentId) return;
      if (e.key === 'Escape' && !remoteControlEnabled) {
        closeRemoteModal();
        return;
      }
      if (!remoteControlEnabled) return;
      e.preventDefault();
      sendWS({
        type: 'remote_input',
        targetId: remoteAgentId,
        input: {
          kind: 'keydown',
          key: e.key,
          code: e.code,
          ctrl: e.ctrlKey,
          alt: e.altKey,
          shift: e.shiftKey,
          meta: e.metaKey
        }
      });
    });

    remoteScreenBody.addEventListener('keyup', (e) => {
      if (!remoteAgentId || !remoteControlEnabled) return;
      e.preventDefault();
      sendWS({
        type: 'remote_input',
        targetId: remoteAgentId,
        input: {
          kind: 'keyup',
          key: e.key,
          code: e.code,
          ctrl: e.ctrlKey,
          alt: e.altKey,
          shift: e.shiftKey,
          meta: e.metaKey
        }
      });
    });

    btnRemoteToggleControl.addEventListener('click', () => {
      remoteControlEnabled = !remoteControlEnabled;
      updateRemoteControlButton();
      if (remoteAgentId) {
        sendWS({ type: 'input_lock_cmd', targetId: remoteAgentId, locked: remoteControlEnabled, blackScreen: false });
      }
      remoteScreenBody.focus();
    });

    btnRemoteFullscreen.addEventListener('click', () => {
      if (isFullscreenActive()) {
        exitFullscreenDoc().catch(() => {});
      } else {
        requestFullscreenEl(remoteModal).catch(() => {});
      }
      remoteScreenBody.focus();
    });

    btnRemoteClose.addEventListener('click', closeRemoteModal);

    /* ---------------- Global Policies & Bulk Lab Controls ---------------- */

    btnAllAudioLockedMute.addEventListener('click', () => {
      sendWS({ type: 'audio_cmd', targetId: 'all', audioMode: 'locked_mute' });
      showToast('Tüm sınıfta ses kısıldı ve kilitlendi (öğrenciler açamaz)');
    });
    btnAllAudioLockedUnmute.addEventListener('click', () => {
      sendWS({ type: 'audio_cmd', targetId: 'all', audioMode: 'locked_unmute' });
      showToast('Tüm sınıfta ses açıldı ve kilitlendi');
    });
    btnAllAudioFree.addEventListener('click', () => {
      sendWS({ type: 'audio_cmd', targetId: 'all', audioMode: 'free' });
      showToast('Ses kontrolü öğrenci kullanımına bırakıldı');
    });

    btnGlobalCameraToggle.addEventListener('click', () => {
      const nextBlocked = !globalCameraBlocked;
      sendWS({ type: 'camera_cmd', blocked: nextBlocked });
      showToast(nextBlocked ? 'Tüm sınıfta kamera kullanımı kapatıldı' : 'Tüm sınıfta kamera kullanımına izin verildi');
    });

    chkLockOnBroadcast.addEventListener('change', () => {
      sendWS({ type: 'set_lock_on_broadcast', active: chkLockOnBroadcast.checked });
      showToast(chkLockOnBroadcast.checked
        ? 'Ekran paylaşımında öğrenci klavye/faresi otomatik kilitlenecek'
        : 'Ekran paylaşımında klavye/fare kilidi kapatıldı');
    });

    btnToggleManualInputLock.addEventListener('click', () => {
      const nextLocked = !inputLockedActive;
      sendWS({ type: 'input_lock_cmd', targetId: 'all', locked: nextLocked });
      showToast(nextLocked ? 'Tüm öğrenci bilgisayarlarında klavye ve fare kilitlendi' : 'Öğrenci klavye ve fare kilidi açıldı');
    });

    btnMonitorAllLock.addEventListener('click', () => {
      if (agentsMap.size === 0) return showToast('Bağlı öğrenci ajanı yok');
      const nextLocked = !inputLockedActive;
      sendWS({ type: 'input_lock_cmd', targetId: 'all', locked: nextLocked });
      showToast(nextLocked
        ? 'Tüm öğrenci bilgisayarları kilitlendi (klavye ve fare kapalı)'
        : 'Tüm öğrenci bilgisayarlarının kilidi açıldı');
    });

    btnBulkActionsMenu.addEventListener('click', (e) => {
      e.stopPropagation();
      const willOpen = bulkActionsMenu.classList.contains('hidden');
      closeAllDropdowns(bulkActionsMenu);
      bulkActionsMenu.classList.toggle('hidden', !willOpen);
    });

    menuAllRestart.addEventListener('click', async () => {
      closeAllDropdowns(null);
      if (agentsMap.size === 0) return showToast('Bağlı öğrenci ajanı yok');
      const ok = await showConfirmModal({
        title: 'Tüm Bilgisayarları Yeniden Başlat',
        message: `Bağlı TÜM (${agentsMap.size}) öğrenci bilgisayarlarını YENİDEN BAŞLATMAK istediğinize emin misiniz?`,
        confirmText: 'Tümünü Yeniden Başlat',
        variant: 'warn'
      });
      if (ok) {
        sendWS({ type: 'power_cmd', targetId: 'all', action: 'restart' });
        showToast('Tüm bilgisayarlara yeniden başlatma komutu gönderildi');
      }
    });

    menuAllShutdown.addEventListener('click', async () => {
      closeAllDropdowns(null);
      if (agentsMap.size === 0) return showToast('Bağlı öğrenci ajanı yok');
      const ok = await showConfirmModal({
        title: 'Tüm Bilgisayarları Kapat',
        message: `Bağlı TÜM (${agentsMap.size}) öğrenci bilgisayarlarını KAPATMAK istediğinize emin misiniz?`,
        confirmText: 'Tümünü Kapat',
        variant: 'danger'
      });
      if (ok) {
        sendWS({ type: 'power_cmd', targetId: 'all', action: 'shutdown' });
        showToast('Tüm bilgisayarlara kapatma komutu gönderildi');
      }
    });

    /* ---------------- Messaging & Link Sharing ---------------- */

    function saveSentMessages() {
      try {
        localStorage.setItem(SENT_MSG_STORAGE_KEY, JSON.stringify(sentMessages.slice(0, 25)));
      } catch {}
    }

    function renderSentHistory() {
      if (sentMessages.length === 0) {
        sentMsgHistory.innerHTML = '<div class="empty-list">Henüz mesaj gönderilmedi.</div>';
        return;
      }
      sentMsgHistory.innerHTML = sentMessages.map((m, idx) => `
        <div class="msg-history-item">
          <div class="msg-history-meta">
            <strong>Hedef: ${escapeHtml(m.targetLabel || 'Tüm Sınıf')}</strong>
            <span>${escapeHtml(m.time || '')}</span>
          </div>
          ${m.message ? `<div style="white-space: pre-wrap; word-break: break-word;">${linkifyText(m.message)}</div>` : ''}
          ${m.url ? `<div style="margin-top: 6px;"><a href="${escapeHtml(m.url)}" target="_blank" rel="noopener noreferrer">${escapeHtml(m.url)}</a>${m.openUrl ? ' <span class="badge info" style="margin-left:6px;">Otomatik Aç</span>' : ''}</div>` : ''}
          <div style="display: flex; justify-content: flex-end; gap: 6px; margin-top: 10px;">
            <button class="btn btn-primary btn-xs" data-resend-msg="${idx}" type="button">Tekrar Gönder</button>
            <button class="btn btn-danger-soft btn-xs" data-delete-msg="${idx}" type="button">Sil</button>
          </div>
        </div>
      `).join('');
    }

    sentMsgHistory.addEventListener('click', (e) => {
      const resendBtn = e.target.closest('[data-resend-msg]');
      if (resendBtn) {
        const idx = Number(resendBtn.dataset.resendMsg);
        const item = sentMessages[idx];
        if (!item) return;
        const targetId = selectMsgTarget.value || item.targetId || 'all';
        const opt = selectMsgTarget.selectedOptions[0];
        if (sendWS({
          type: 'send_message',
          targetId,
          message: item.message || '',
          url: item.url || '',
          openUrl: Boolean(item.openUrl)
        })) {
          item.time = new Date().toLocaleTimeString('tr-TR');
          item.targetId = targetId;
          item.targetLabel = opt ? opt.textContent : (item.targetLabel || 'Tüm Sınıf');
          // Move re-sent message to top of list
          sentMessages.splice(idx, 1);
          sentMessages.unshift(item);
          saveSentMessages();
          renderSentHistory();
          showToast('Mesaj tekrar gönderildi');
        }
        return;
      }

      const delBtn = e.target.closest('[data-delete-msg]');
      if (delBtn) {
        const idx = Number(delBtn.dataset.deleteMsg);
        if (idx >= 0 && idx < sentMessages.length) {
          sentMessages.splice(idx, 1);
          saveSentMessages();
          renderSentHistory();
        }
      }
    });

    btnSendMsg.addEventListener('click', () => {
      const targetId = selectMsgTarget.value || 'all';
      const message = textareaMsgBody.value.trim();
      let url = inputMsgUrl.value.trim();
      const openUrl = chkOpenUrlAuto.checked;

      if (!message && !url) {
        showToast('Lütfen bir mesaj veya paylaşılacak link yazın');
        return;
      }
      if (url && !/^https?:\/\//i.test(url)) url = 'https://' + url;

      if (sendWS({ type: 'send_message', targetId, message, url, openUrl })) {
        const opt = selectMsgTarget.selectedOptions[0];
        sentMessages.unshift({
          targetId,
          targetLabel: opt ? opt.textContent : 'Tüm Sınıf',
          message,
          url,
          openUrl,
          time: new Date().toLocaleTimeString('tr-TR')
        });
        if (sentMessages.length > 25) sentMessages.pop();
        saveSentMessages();
        renderSentHistory();
        textareaMsgBody.value = '';
        inputMsgUrl.value = '';
        showToast('Mesaj / link gönderildi');
      }
    });

    renderSentHistory();

    const THEME_STORAGE_KEY = 'lancast_theme';
    function applyTheme(theme, notify) {
      const next = theme === 'light' ? 'light' : 'dark';
      if (next === 'light') {
        document.documentElement.setAttribute('data-theme', 'light');
      } else {
        document.documentElement.removeAttribute('data-theme');
      }
      try { localStorage.setItem(THEME_STORAGE_KEY, next); } catch {}
      if (btnThemeDark) btnThemeDark.classList.toggle('active', next === 'dark');
      if (btnThemeLight) btnThemeLight.classList.toggle('active', next === 'light');
      if (notify) {
        showToast(next === 'light' ? 'Açık tema etkinleştirildi' : 'Koyu tema etkinleştirildi');
      }
    }

    let savedTheme = 'dark';
    try { savedTheme = localStorage.getItem(THEME_STORAGE_KEY) || 'dark'; } catch {}
    applyTheme(savedTheme, false);

    btnThemeDark.addEventListener('click', () => applyTheme('dark', true));
    btnThemeLight.addEventListener('click', () => applyTheme('light', true));

    chkRequireTeacherPin.addEventListener('change', async () => {
      const nextVal = chkRequireTeacherPin.checked;
      chkRequireTeacherPin.disabled = true;
      try {
        const res = await fetch('/api/settings', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ requireTeacherPin: nextVal })
        });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error((data && data.error) || 'Ayar kaydedilemedi');
        syncAuthSettingsUI(data.requireTeacherPin);
        showToast(data.requireTeacherPin
          ? 'Açılışta PIN / şifre sorma açıldı'
          : 'Açılışta PIN / şifre sorma kapatıldı (bu bilgisayardan doğrudan giriş)');
      } catch (err) {
        chkRequireTeacherPin.checked = !nextVal;
        showToast('Ayar kaydedilemedi: ' + err.message);
      } finally {
        chkRequireTeacherPin.disabled = false;
      }
    });

    btnSaveNewPin.addEventListener('click', async () => {
      const newPin = inputNewSettingsPin.value.trim();
      if (newPin.length < 4) {
        showToast('PIN / şifre en az 4 karakter olmalıdır');
        inputNewSettingsPin.focus();
        return;
      }
      btnSaveNewPin.disabled = true;
      try {
        const res = await fetch('/api/settings', {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ newPin })
        });
        const data = await res.json();
        if (!res.ok || !data.ok) throw new Error((data && data.error) || 'PIN güncellenemedi');
        inputNewSettingsPin.value = '';
        showToast('PIN / şifre güncellendi ve kaydedildi');
      } catch (err) {
        showToast('Hata: ' + err.message);
      } finally {
        btnSaveNewPin.disabled = false;
      }
    });

    /* ---------------- OTA Agent Updater (Ayarlar) ---------------- */

    function setAgentUpdateFile(file) {
      selectedAgentUpdateFile = file || null;
      if (!selectedAgentUpdateFile) {
        agentUpdateFileLabel.textContent = 'Güncel ajan dosyasını seçmek için tıklayın veya sürükleyin';
        agentUpdateHint.textContent = 'Dosya seçilmedi.';
        btnPushAgentUpdate.disabled = true;
        return;
      }
      agentUpdateFileLabel.textContent = `${selectedAgentUpdateFile.name} (${formatBytes(selectedAgentUpdateFile.size)})`;
      const detectedOS = selectedAgentUpdateFile.name.toLowerCase().endsWith('.exe') ? 'Windows' : 'Linux';
      agentUpdateHint.textContent = `Seçili dosya hazır (${detectedOS} ajanı)`;
      btnPushAgentUpdate.disabled = false;
    }

    function renderAgentUpdateStatus(info) {
      if (!info) return;
      agentUpdateStatusBox.classList.remove('hidden');
      agentUpdateStatusName.textContent = `${info.fileName} (${(info.os || '').toUpperCase()})`;
      const shortSha = info.sha256 ? info.sha256.slice(0, 12) : '';
      agentUpdateStatusMeta.textContent = `${formatBytes(info.size)} • ${info.sentAt} • SHA-256: ${shortSha}…`;
      const done = info.totalTargets > 0 && info.successCount >= info.totalTargets;
      agentUpdateProgressBadge.className = info.failedCount > 0 ? 'badge warn' : (done ? 'badge live' : 'badge info');
      agentUpdateProgressBadge.textContent = info.failedCount > 0
        ? `${info.successCount}/${info.totalTargets} Güncellendi (${info.failedCount} Hata)`
        : `${info.successCount}/${info.totalTargets} Bilgisayar Güncellendi`;
    }

    agentUpdateDropzone.addEventListener('click', () => inputAgentUpdateFile.click());
    inputAgentUpdateFile.addEventListener('change', () => {
      if (inputAgentUpdateFile.files && inputAgentUpdateFile.files[0]) {
        setAgentUpdateFile(inputAgentUpdateFile.files[0]);
      }
      inputAgentUpdateFile.value = '';
    });
    agentUpdateDropzone.addEventListener('dragover', (e) => {
      e.preventDefault();
      agentUpdateDropzone.classList.add('dragover');
    });
    agentUpdateDropzone.addEventListener('dragleave', () => agentUpdateDropzone.classList.remove('dragover'));
    agentUpdateDropzone.addEventListener('drop', (e) => {
      e.preventDefault();
      agentUpdateDropzone.classList.remove('dragover');
      if (e.dataTransfer && e.dataTransfer.files && e.dataTransfer.files[0]) {
        setAgentUpdateFile(e.dataTransfer.files[0]);
      }
    });

    btnPushAgentUpdate.addEventListener('click', async () => {
      if (!selectedAgentUpdateFile) return;
      const targetId = selectAgentUpdateTarget.value || 'all';
      const targetOs = selectAgentUpdateOS.value || 'auto';
      const targetOpt = selectAgentUpdateTarget.selectedOptions[0];
      const targetLabel = targetOpt ? targetOpt.textContent : 'Tüm uygun bilgisayarlar';

      const ok = await showConfirmModal({
        title: 'Öğrenci Ajanlarını Güncelle',
        message: `"${selectedAgentUpdateFile.name}" dosyası "${targetLabel}" hedefine gönderilecek ve ajanlar otomatik olarak güncellenip yeniden başlatılacak. Devam edilsin mi?`,
        confirmText: 'Gönder ve Güncelle',
        variant: 'warn'
      });
      if (!ok) return;

      const form = new FormData();
      form.append('file', selectedAgentUpdateFile, selectedAgentUpdateFile.name);
      form.append('targetOs', targetOs);
      form.append('targetId', targetId);

      btnPushAgentUpdate.disabled = true;
      agentUpdateHint.textContent = 'Güncel ajan yükleniyor ve öğrenci bilgisayarlarına gönderiliyor...';

      try {
        const res = await fetch('/api/agent-update/push', { method: 'POST', body: form });
        if (!res.ok) {
          const errText = await res.text();
          throw new Error(errText || `HTTP ${res.status}`);
        }
        const data = await res.json();
        setAgentUpdateFile(null);
        if (data.totalTargets === 0) {
          showToast('Uygun işletim sistemine sahip bağlı öğrenci ajanı bulunamadı');
        } else {
          showToast(`Güncelleme ${data.totalTargets} bilgisayara gönderildi; ajanlar birkaç saniye içinde yeniden bağlanacak`);
        }
      } catch (err) {
        showToast('Ajan güncelleme hatası: ' + err.message);
        agentUpdateHint.textContent = 'Hata: ' + err.message;
        btnPushAgentUpdate.disabled = false;
      }
    });

    /* ---------------- Deep Freeze Bulk Control (Ayarlar) ---------------- */

    function renderDeepFreezeStatus(info) {
      if (!info || !deepFreezeStatusBox) return;
      deepFreezeStatusBox.classList.remove('hidden');
      const isPassive = info.action === 'passive';
      deepFreezeStatusName.textContent = isPassive ? 'Deep Freeze: Hepsini Pasif Yap' : 'Deep Freeze: Hepsini Aktif Yap';
      deepFreezeStatusMeta.textContent = `${info.exePath} • ${info.sentAt}`;
      const done = info.totalTargets > 0 && info.successCount >= info.totalTargets;
      deepFreezeProgressBadge.className = info.failedCount > 0 ? 'badge warn' : (done ? 'badge live' : 'badge info');
      deepFreezeProgressBadge.textContent = info.failedCount > 0
        ? `${info.successCount}/${info.totalTargets} Çalıştırıldı (${info.failedCount} Hata)`
        : `${info.successCount}/${info.totalTargets} PC Çalıştırdı`;

      const errEntries = info.errors ? Object.entries(info.errors) : [];
      if (errEntries.length > 0) {
        deepFreezeErrorList.textContent = errEntries.map(([pc, err]) => `${pc}: ${err}`).join(' • ');
        deepFreezeErrorList.classList.remove('hidden');
      } else {
        deepFreezeErrorList.textContent = '';
        deepFreezeErrorList.classList.add('hidden');
      }
    }

    async function triggerBulkDeepFreeze(action) {
      const winAgents = Array.from(agentsMap.values()).filter((a) => (a.os || '').toLowerCase() === 'windows');
      if (winAgents.length === 0) {
        showToast('Bağlı Windows öğrenci bilgisayarı bulunamadı');
        return;
      }

      const isPassive = action === 'passive';
      const exePath = isPassive ? 'C:\\Windows\\pasifyap.exe' : 'C:\\Windows\\aktifyap.exe';
      const ok = await showConfirmModal({
        title: isPassive ? 'Deep Freeze — Hepsini Pasif Yap' : 'Deep Freeze — Hepsini Aktif Yap',
        message: `Bağlı ${winAgents.length} Windows öğrenci bilgisayarında "${exePath}" dosyası otomatik çalıştırılacak. Devam edilsin mi?`,
        confirmText: isPassive ? 'Hepsini Pasif Yap' : 'Hepsini Aktif Yap',
        variant: isPassive ? 'warn' : 'danger'
      });
      if (!ok) return;

      if (sendWS({ type: 'deepfreeze_cmd', targetId: 'all', action })) {
        showToast(`${winAgents.length} Windows bilgisayara "${exePath}" komutu gönderildi`);
      }
    }

    btnDeepFreezePassive.addEventListener('click', () => triggerBulkDeepFreeze('passive'));
    btnDeepFreezeActive.addEventListener('click', () => triggerBulkDeepFreeze('active'));

    /* ---------------- Teacher WebSocket ---------------- */

    function connectWS() {
      if (!authenticated) return;
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }

      ws = new WebSocket(buildWSUrl('role=teacher'));

      ws.onopen = () => {
        reconnectDelay = 1000;
        elWsBadge.className = 'badge live';
        elWsText.textContent = 'Sunucu: Bağlı';
        if (activeTab === 'monitor') sendWS({ type: 'set_monitoring', active: true });
        if (remoteAgentId) sendWS({ type: 'start_remote', targetId: remoteAgentId });
        if (!localStream) {
          updateBroadcastUI(false);
        } else {
          publishStreamToSFU().catch((err) => console.error('Yeniden yayın hatası:', err));
        }
      };

      ws.onmessage = async (event) => {
        let msg;
        try { msg = JSON.parse(event.data); } catch { return; }

        switch (msg.type) {
          case 'server_info':
            if (msg.data) {
              agentCmdExample.textContent = `lancast-agent-bg.exe -pin <PIN>`;
              if (settingsTeacherUrl) settingsTeacherUrl.textContent = msg.data.teacherURL || window.location.origin + '/teacher';
              if (settingsStudentUrl) settingsStudentUrl.textContent = msg.data.studentURL || '-';
              syncAuthSettingsUI(msg.data.requireTeacherPin);
              if (msg.data.blackout) {
                updateBlackoutUI(msg.data.blackout.active, msg.data.blackout.message);
              }
              updateGlobalCameraUI(msg.data.globalCameraBlocked);
              updateGlobalAudioUI(msg.data.globalAudioMode);
              updateInputLockUI(msg.data.inputLockedActive, msg.data.lockInputOnBroadcast);
              if (!localStream) {
                updateBroadcastUI(Boolean(msg.data.broadcasting));
              }
            }
            break;

          case 'students_update':
            renderStudentList(msg.data);
            break;

          case 'agents_update':
            renderAgentsGrid((msg.data && msg.data.agents) || []);
            break;

          case 'files_update':
            renderSharedFiles(msg.data);
            break;

          case 'agent_update_status':
            renderAgentUpdateStatus(msg.data);
            break;

          case 'deepfreeze_status':
            renderDeepFreezeStatus(msg.data);
            break;

          case 'agent_frame':
            if (msg.id && msg.data) {
              const dataUrl = 'data:image/jpeg;base64,' + msg.data;
              if (msg.mode === 'thumb') {
                thumbCache.set(msg.id, dataUrl);
                const card = monitorGrid.querySelector(`[data-agent-id="${msg.id}"]`);
                if (card) applyThumbnailToCard(card, dataUrl);
              } else if (msg.mode === 'remote' && msg.id === remoteAgentId) {
                remoteScreenImg.src = dataUrl;
                remoteScreenImg.classList.remove('hidden');
                remoteLoadingText.classList.add('hidden');
              }
            }
            break;

          case 'remote_stopped':
            if (msg.id === remoteAgentId) {
              closeRemoteModal();
              showToast(msg.message || 'Uzaktan bağlantı sona erdi');
            }
            break;

          case 'notice':
            if (msg.message) showToast(msg.message);
            break;

          case 'answer':
            if (pc && msg.sdp) {
              try {
                await pc.setRemoteDescription({ type: 'answer', sdp: msg.sdp });
                for (const cand of pendingCandidates) await pc.addIceCandidate(cand);
                pendingCandidates = [];
                updateBroadcastUI(true);
                updatePreviewStats();
              } catch (err) {
                showToast('WebRTC bağlantı hatası: ' + err.message);
              }
            }
            break;

          case 'candidate':
            if (pc && msg.candidate) {
              if (pc.remoteDescription) pc.addIceCandidate(msg.candidate).catch(() => {});
              else pendingCandidates.push(msg.candidate);
            }
            break;

          case 'error':
            showToast(msg.message || 'Sunucu hatası oluştu');
            break;
        }
      };

      ws.onclose = () => {
        if (!authenticated) return;
        elWsBadge.className = 'badge warn';
        elWsText.textContent = 'Sunucu: Yeniden bağlanıyor...';
        reconnectTimer = setTimeout(() => {
          reconnectDelay = Math.min(reconnectDelay * 1.5, 3000);
          connectWS();
        }, reconnectDelay);
      };

      ws.onerror = () => ws.close();
    }

    /* ---------------- Teacher WebRTC Broadcast ---------------- */

    async function applyMaxBitrate() {
      if (!videoSender) return;
      const mbps = Number(selBitrate.value) || 3;
      try {
        const params = videoSender.getParameters();
        if (!params.encodings || params.encodings.length === 0) params.encodings = [{}];
        params.encodings[0].maxBitrate = mbps * 1_000_000;
        params.degradationPreference = 'maintain-resolution';
        await videoSender.setParameters(params);
        updatePreviewStats();
      } catch {}
    }

    async function publishStreamToSFU() {
      if (!localStream) return;
      closePeerConnection();

      pc = new RTCPeerConnection(RTC_CONFIG);
      pendingCandidates = [];
      videoSender = null;

      pc.onicecandidate = (e) => {
        if (e.candidate) sendWS({ type: 'candidate', candidate: e.candidate.toJSON() });
      };

      pc.oniceconnectionstatechange = () => {
        if (!pc) return;
        if (pc.iceConnectionState === 'failed' && localStream && ws && ws.readyState === WebSocket.OPEN) {
          showToast('WebRTC bağlantısı koptu, yeniden başlatılıyor...');
          publishStreamToSFU().catch(() => {});
        }
      };

      for (const track of localStream.getTracks()) {
        const sender = pc.addTrack(track, localStream);
        if (track.kind === 'video') videoSender = sender;
      }

      await applyMaxBitrate();

      const offer = await pc.createOffer();
      await pc.setLocalDescription(offer);
      if (!sendWS({ type: 'offer', sdp: offer.sdp })) {
        throw new Error('Sunucu WebSocket bağlantısı açık değil');
      }
    }

    function closePeerConnection() {
      if (pc) {
        pc.onicecandidate = null;
        pc.oniceconnectionstatechange = null;
        pc.close();
        pc = null;
      }
      videoSender = null;
      pendingCandidates = [];
    }

    async function startSharing() {
      if (!navigator.mediaDevices || !navigator.mediaDevices.getDisplayMedia) {
        showToast('Ekran paylaşımı için paneli http://localhost:8090/teacher adresinden açın.');
        return;
      }

      const fps = Number(selFps.value) || 30;
      const res = selResolution.value;
      const videoConstraints = { frameRate: { ideal: fps, max: fps }, cursor: 'always' };
      if (res === '720') {
        videoConstraints.width = { max: 1280 };
        videoConstraints.height = { max: 720 };
      } else if (res === '1080') {
        videoConstraints.width = { max: 1920 };
        videoConstraints.height = { max: 1080 };
      }

      try {
        localStream = await navigator.mediaDevices.getDisplayMedia({
          video: videoConstraints,
          audio: chkAudio.checked
        });
      } catch (err) {
        if (err && err.name !== 'NotAllowedError') {
          showToast('Ekran yakalama başlatılamadı: ' + err.message);
        }
        return;
      }

      const videoTrack = localStream.getVideoTracks()[0];
      if (!videoTrack) {
        stopSharing();
        return;
      }
      if ('contentHint' in videoTrack) videoTrack.contentHint = 'detail';
      videoTrack.onended = () => stopSharing();

      elPreview.srcObject = localStream;
      elPlaceholder.classList.add('hidden');
      updatePreviewStats();

      try {
        await publishStreamToSFU();
        updateBroadcastUI(true);
        showToast(chkLockOnBroadcast.checked
          ? 'Ekran paylaşımı başladı (öğrenci klavye/faresi kilitlendi)'
          : 'Ekran paylaşımı başlatıldı');
      } catch (err) {
        showToast('Yayın başlatılamadı: ' + err.message);
        stopSharing();
      }
    }

    function stopSharing() {
      closePeerConnection();
      if (localStream) {
        for (const track of localStream.getTracks()) {
          track.onended = null;
          track.stop();
        }
        localStream = null;
      }
      elPreview.srcObject = null;
      sendWS({ type: 'stop_broadcast' });
      updateBroadcastUI(false);
    }

    btnStart.addEventListener('click', startSharing);
    btnStop.addEventListener('click', () => {
      stopSharing();
      showToast('Yayın durduruldu (öğrenci klavye/fare kilidi açıldı)');
    });

    selBitrate.addEventListener('change', () => {
      if (isBroadcasting && videoSender) {
        applyMaxBitrate();
        showToast(`Maksimum bitrate ${selBitrate.value} Mbps olarak güncellendi`);
      }
    });

    btnToggleBlackout.addEventListener('click', () => {
      const nextState = !blackoutActive;
      const message = inputBlackoutMsg.value.trim() || 'Beni Dinleyin';
      if (sendWS({ type: 'blackout', active: nextState, message })) {
        updateBlackoutUI(nextState, message);
        showToast(nextState ? 'Tüm öğrenci ekranları karartıldı' : 'Ekran karartma kaldırıldı');
      }
    });

    inputBlackoutMsg.addEventListener('keydown', (e) => {
      if (e.key === 'Enter' && blackoutActive) {
        const message = inputBlackoutMsg.value.trim() || 'Beni Dinleyin';
        sendWS({ type: 'blackout', active: true, message });
        showToast('Duyuru mesajı güncellendi');
      }
    });

    presetChips.forEach((chip) => {
      chip.addEventListener('click', () => {
        const text = chip.getAttribute('data-preset') || '';
        inputBlackoutMsg.value = text;
        if (blackoutActive) {
          sendWS({ type: 'blackout', active: true, message: text });
          showToast('Duyuru mesajı güncellendi');
        }
      });
    });

    window.addEventListener('beforeunload', () => {
      if (isBroadcasting) sendWS({ type: 'stop_broadcast' });
      if (remoteAgentId) sendWS({ type: 'stop_remote' });
    });

    checkAuthAndStart();
  }

  /* ========================================================================
   * STUDENT VIEWER
   * ======================================================================== */

  function initStudent() {
    const stage = document.getElementById('studentStage');
    const remoteVideo = document.getElementById('remoteVideo');
    const waitingOverlay = document.getElementById('waitingOverlay');
    const waitingSubtext = document.getElementById('waitingSubtext');
    const waitingDeskName = document.getElementById('waitingDeskName');
    const btnWaitingEditName = document.getElementById('btnWaitingEditName');

    const toolbar = document.getElementById('studentToolbar');
    const liveBadge = document.getElementById('studentLiveBadge');
    const connText = document.getElementById('studentConnText');
    const toolbarDeskName = document.getElementById('toolbarDeskName');
    const btnToolbarName = document.getElementById('btnToolbarName');
    const btnStudentMessages = document.getElementById('btnStudentMessages');
    const studentMsgCount = document.getElementById('studentMsgCount');
    const btnToggleMute = document.getElementById('btnToggleMute');
    const btnToggleFullscreen = document.getElementById('btnToggleFullscreen');

    const blackoutOverlay = document.getElementById('blackoutOverlay');
    const blackoutMessageText = document.getElementById('blackoutMessageText');

    const fullscreenPrompt = document.getElementById('fullscreenPrompt');
    const btnAcceptFullscreen = document.getElementById('btnAcceptFullscreen');
    const btnDismissFullscreen = document.getElementById('btnDismissFullscreen');

    const studentMsgModal = document.getElementById('studentMsgModal');
    const studentMsgTime = document.getElementById('studentMsgTime');
    const studentMsgContent = document.getElementById('studentMsgContent');
    const studentMsgLinkBox = document.getElementById('studentMsgLinkBox');
    const studentMsgLinkText = document.getElementById('studentMsgLinkText');
    const studentMsgLinkBtn = document.getElementById('studentMsgLinkBtn');
    const btnCloseStudentMsg = document.getElementById('btnCloseStudentMsg');

    const nameModal = document.getElementById('nameModal');
    const inputDeskName = document.getElementById('inputDeskName');
    const btnSaveName = document.getElementById('btnSaveName');
    const btnSkipName = document.getElementById('btnSkipName');

    let ws = null;
    let reconnectDelay = 1000;
    let reconnectTimer = null;

    let pc = null;
    let remoteStream = null;
    let pendingCandidates = [];
    let recoveryTimer = null;

    let isWatching = false;
    let serverBroadcasting = false;
    let streamWatchdogTimer = null;
    let userMuted = true;
    let isBlackout = false;
    let hideToolbarTimer = null;
    let hoveringToolbar = false;
    let receivedMessages = [];

    const params = new URLSearchParams(window.location.search);
    const isKioskMode = params.get('kiosk') === '1';
    if (isKioskMode) {
      userMuted = false; // kiosk browser starts with --autoplay-policy=no-user-gesture-required
      toolbar.classList.add('hidden');
    }
    const urlName = (params.get('name') || '').trim().slice(0, 32);
    let deskName = '';
    if (urlName) {
      deskName = urlName;
      try { localStorage.setItem(STORAGE_NAME_KEY, deskName); } catch {}
    } else {
      try { deskName = (localStorage.getItem(STORAGE_NAME_KEY) || '').trim().slice(0, 32); } catch {}
    }

    function syncDeskNameUI(name) {
      const display = name || 'Belirtilmedi';
      waitingDeskName.textContent = display;
      toolbarDeskName.textContent = display;
    }
    syncDeskNameUI(deskName);

    function openNameModal() {
      inputDeskName.value = deskName;
      nameModal.classList.remove('hidden');
      setTimeout(() => inputDeskName.focus(), 50);
    }

    function closeNameModal() {
      nameModal.classList.add('hidden');
    }

    function saveDeskName(newName) {
      const cleaned = newName.trim().slice(0, 32);
      if (cleaned) {
        deskName = cleaned;
        try { localStorage.setItem(STORAGE_NAME_KEY, deskName); } catch {}
        syncDeskNameUI(deskName);
        sendWS({ type: 'set_name', name: deskName });
      }
      closeNameModal();
    }

    if (!deskName && !isKioskMode) openNameModal();

    function sendWS(payload) {
      if (ws && ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify(payload));
        return true;
      }
      return false;
    }

    function showClassroomMessageModal(entry) {
      if (!entry) return;
      studentMsgTime.textContent = entry.sentAt || '';
      if (entry.message) {
        studentMsgContent.innerHTML = linkifyText(entry.message);
        studentMsgContent.classList.remove('hidden');
      } else {
        studentMsgContent.classList.add('hidden');
      }

      if (entry.url) {
        const isSharedFile = entry.url.includes('/api/files/');
        studentMsgLinkText.textContent = isSharedFile ? 'Öğretmen tarafından paylaşılan dosya' : entry.url;
        studentMsgLinkBtn.textContent = isSharedFile ? 'Dosyayı İndir' : 'Bağlantıyı Aç';
        studentMsgLinkBtn.href = entry.url;
        studentMsgLinkBox.classList.remove('hidden');
      } else {
        studentMsgLinkBox.classList.add('hidden');
      }
      studentMsgModal.classList.remove('hidden');
    }

    function recordMessage(entry, openPopup) {
      if (!entry) return;
      receivedMessages.unshift(entry);
      if (receivedMessages.length > 20) receivedMessages.pop();
      studentMsgCount.textContent = String(receivedMessages.length);
      btnStudentMessages.classList.remove('hidden');
      if (openPopup) showClassroomMessageModal(entry);
    }

    function updateMuteUI() {
      if (remoteVideo.muted) {
        btnToggleMute.textContent = 'Ses Kapalı (Aç)';
        btnToggleMute.className = 'btn btn-secondary btn-sm';
      } else {
        btnToggleMute.textContent = 'Ses Açık (Kapat)';
        btnToggleMute.className = 'btn btn-primary btn-sm';
      }
    }

    function updateFullscreenUI() {
      const active = isFullscreenActive();
      btnToggleFullscreen.textContent = active ? 'Tam Ekrandan Çık' : 'Tam Ekran';
      if (active) fullscreenPrompt.classList.add('hidden');
    }

    function showWaiting(subtitle) {
      isWatching = false;
      waitingOverlay.classList.remove('hidden');
      if (subtitle) waitingSubtext.textContent = subtitle;
      liveBadge.className = 'badge';
      connText.textContent = 'Yayın Bekleniyor';
      revealToolbar(true);
    }

    function startStreamWatchdog() {
      clearInterval(streamWatchdogTimer);
      streamWatchdogTimer = setInterval(() => {
        if (serverBroadcasting && !isWatching && ws && ws.readyState === WebSocket.OPEN) {
          sendWS({ type: 'request_stream' });
        } else if (!serverBroadcasting || isWatching) {
          clearInterval(streamWatchdogTimer);
          streamWatchdogTimer = null;
        }
      }, 3000);
    }

    function showLive() {
      isWatching = true;
      clearInterval(streamWatchdogTimer);
      streamWatchdogTimer = null;
      waitingOverlay.classList.add('hidden');
      liveBadge.className = 'badge live';
      connText.textContent = 'CANLI';
      scheduleHideToolbar();
    }

    function revealToolbar(keepVisible) {
      toolbar.classList.remove('auto-hidden');
      clearTimeout(hideToolbarTimer);
      if (!keepVisible && isWatching && !hoveringToolbar) scheduleHideToolbar();
    }

    function scheduleHideToolbar() {
      clearTimeout(hideToolbarTimer);
      if (!isWatching || hoveringToolbar) return;
      hideToolbarTimer = setTimeout(() => {
        if (isWatching && !hoveringToolbar) toolbar.classList.add('auto-hidden');
      }, 3000);
    }

    function applyBlackout(active, message) {
      isBlackout = Boolean(active);
      if (isBlackout) {
        blackoutMessageText.textContent = message || 'Beni Dinleyin';
        blackoutOverlay.classList.remove('hidden');
        remoteVideo.muted = true;
      } else {
        blackoutOverlay.classList.add('hidden');
        remoteVideo.muted = userMuted;
        updateMuteUI();
      }
    }

    function cleanupPeerConnection() {
      clearTimeout(recoveryTimer);
      recoveryTimer = null;
      if (pc) {
        pc.ontrack = null;
        pc.onicecandidate = null;
        pc.oniceconnectionstatechange = null;
        pc.close();
        pc = null;
      }
      remoteStream = null;
      pendingCandidates = [];
      remoteVideo.srcObject = null;
    }

    async function handleOfferFromSFU(offerSDP) {
      cleanupPeerConnection();

      pc = new RTCPeerConnection(RTC_CONFIG);
      remoteStream = new MediaStream();
      pendingCandidates = [];

      liveBadge.className = 'badge warn';
      connText.textContent = 'Bağlanıyor...';

      pc.ontrack = (event) => {
        if (event.streams && event.streams[0]) {
          remoteVideo.srcObject = event.streams[0];
        } else {
          remoteStream.addTrack(event.track);
          remoteVideo.srcObject = remoteStream;
        }
        remoteVideo.muted = isBlackout ? true : userMuted;
        updateMuteUI();

        remoteVideo.play().catch(() => {
          remoteVideo.muted = true;
          userMuted = true;
          updateMuteUI();
          remoteVideo.play().catch(() => {});
        });
        showLive();
      };

      pc.onicecandidate = (e) => {
        if (e.candidate) sendWS({ type: 'candidate', candidate: e.candidate.toJSON() });
      };

      pc.oniceconnectionstatechange = () => {
        if (!pc) return;
        const st = pc.iceConnectionState;
        if (st === 'connected' || st === 'completed') {
          clearTimeout(recoveryTimer);
          recoveryTimer = null;
          if (remoteVideo.srcObject) showLive();
        } else if (st === 'disconnected') {
          liveBadge.className = 'badge warn';
          connText.textContent = 'Yeniden bağlanıyor...';
          clearTimeout(recoveryTimer);
          recoveryTimer = setTimeout(() => {
            if (pc && pc.iceConnectionState === 'disconnected') sendWS({ type: 'request_stream' });
          }, 3500);
        } else if (st === 'failed') {
          liveBadge.className = 'badge warn';
          connText.textContent = 'Bağlantı yenileniyor...';
          clearTimeout(recoveryTimer);
          recoveryTimer = setTimeout(() => sendWS({ type: 'request_stream' }), 1200);
        }
      };

      await pc.setRemoteDescription({ type: 'offer', sdp: offerSDP });
      for (const cand of pendingCandidates) {
        try { await pc.addIceCandidate(cand); } catch {}
      }
      pendingCandidates = [];

      const answer = await pc.createAnswer();
      await pc.setLocalDescription(answer);
      sendWS({ type: 'answer', sdp: answer.sdp });
    }

    function connectWS() {
      if (reconnectTimer) {
        clearTimeout(reconnectTimer);
        reconnectTimer = null;
      }

      const query = new URLSearchParams({ role: 'student' });
      if (deskName) query.set('name', deskName);

      ws = new WebSocket(buildWSUrl(query.toString()));

      ws.onopen = () => {
        reconnectDelay = 1000;
        if (!isWatching) {
          showWaiting('Sunucuya bağlı — yayın başladığında ekran otomatik açılacak.');
        }
      };

      ws.onmessage = async (event) => {
        let msg;
        try { msg = JSON.parse(event.data); } catch { return; }

        switch (msg.type) {
          case 'welcome':
            if (msg.data) {
              if (!deskName && msg.data.name) syncDeskNameUI(msg.data.name);
              if (msg.data.blackout) applyBlackout(msg.data.blackout.active, msg.data.blackout.message);
              if (Array.isArray(msg.data.messages) && msg.data.messages.length > 0) {
                receivedMessages = msg.data.messages.slice().reverse();
                studentMsgCount.textContent = String(receivedMessages.length);
                btnStudentMessages.classList.remove('hidden');
              }
              serverBroadcasting = Boolean(msg.data.broadcasting);
              if (!serverBroadcasting) {
                cleanupPeerConnection();
                showWaiting('Sunucuya bağlı — öğretmen yayını başladığında ekran otomatik açılacak.');
              } else {
                showWaiting('Canlı yayına bağlanılıyor...');
                startStreamWatchdog();
              }
            }
            break;

          case 'offer':
            serverBroadcasting = true;
            if (msg.sdp) {
              try {
                await handleOfferFromSFU(msg.sdp);
              } catch {
                setTimeout(() => sendWS({ type: 'request_stream' }), 1500);
              }
            }
            break;

          case 'candidate':
            if (pc && msg.candidate) {
              if (pc.remoteDescription) pc.addIceCandidate(msg.candidate).catch(() => {});
              else pendingCandidates.push(msg.candidate);
            }
            break;

          case 'stream_stopped':
            serverBroadcasting = false;
            clearInterval(streamWatchdogTimer);
            streamWatchdogTimer = null;
            cleanupPeerConnection();
            if (isKioskMode) {
              try { window.close(); } catch {}
            }
            showWaiting('Öğretmen yayını durdurdu. Yeni yayın bekleniyor...');
            break;

          case 'blackout':
            applyBlackout(msg.active, msg.message);
            if (!msg.active && isKioskMode && !serverBroadcasting) {
              try { window.close(); } catch {}
            }
            break;

          case 'classroom_message':
            if (msg.data) recordMessage(msg.data, true);
            break;

          case 'request_fullscreen':
            if (!isFullscreenActive()) {
              requestFullscreenEl(stage).catch(() => {
                fullscreenPrompt.classList.remove('hidden');
              });
            }
            break;
        }
      };

      ws.onclose = () => {
        cleanupPeerConnection();
        liveBadge.className = 'badge warn';
        connText.textContent = 'Bağlantı Koptu';
        showWaiting('Sunucu bağlantısı koptu. Otomatik yeniden bağlanılıyor...');
        reconnectTimer = setTimeout(() => {
          reconnectDelay = Math.min(reconnectDelay * 1.5, 3000);
          connectWS();
        }, reconnectDelay);
      };

      ws.onerror = () => ws.close();
    }

    btnToggleMute.addEventListener('click', () => {
      userMuted = !userMuted;
      if (!isBlackout) remoteVideo.muted = userMuted;
      updateMuteUI();
    });

    btnToggleFullscreen.addEventListener('click', () => {
      if (isFullscreenActive()) exitFullscreenDoc().catch(() => {});
      else requestFullscreenEl(stage).catch(() => {});
    });

    btnAcceptFullscreen.addEventListener('click', () => {
      fullscreenPrompt.classList.add('hidden');
      requestFullscreenEl(stage).catch(() => {});
    });
    btnDismissFullscreen.addEventListener('click', () => fullscreenPrompt.classList.add('hidden'));

    btnStudentMessages.addEventListener('click', () => {
      if (receivedMessages.length > 0) showClassroomMessageModal(receivedMessages[0]);
    });
    btnCloseStudentMsg.addEventListener('click', () => studentMsgModal.classList.add('hidden'));

    btnWaitingEditName.addEventListener('click', openNameModal);
    btnToolbarName.addEventListener('click', openNameModal);
    btnSaveName.addEventListener('click', () => saveDeskName(inputDeskName.value));
    btnSkipName.addEventListener('click', closeNameModal);
    inputDeskName.addEventListener('keydown', (e) => {
      if (e.key === 'Enter') saveDeskName(inputDeskName.value);
      else if (e.key === 'Escape') closeNameModal();
    });

    remoteVideo.addEventListener('dblclick', () => {
      if (isFullscreenActive()) exitFullscreenDoc().catch(() => {});
      else requestFullscreenEl(stage).catch(() => {});
    });

    toolbar.addEventListener('mouseenter', () => {
      hoveringToolbar = true;
      clearTimeout(hideToolbarTimer);
    });
    toolbar.addEventListener('mouseleave', () => {
      hoveringToolbar = false;
      scheduleHideToolbar();
    });
    ['mousemove', 'mousedown', 'touchstart', 'keydown'].forEach((evt) => {
      window.addEventListener(evt, () => revealToolbar(false), { passive: true });
    });

    ['fullscreenchange', 'webkitfullscreenchange', 'mozfullscreenchange'].forEach((evt) => {
      document.addEventListener(evt, updateFullscreenUI);
    });

    updateMuteUI();
    updateFullscreenUI();
    connectWS();
  }
})();
