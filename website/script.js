(() => {
  'use strict';

  /* ========================================================================
   * 1. SCROLL PROGRESS HAIRLINE & REVEAL CHOREOGRAPHY
   * ======================================================================== */
  const progressBar = document.getElementById('scrollProgress');
  function updateScrollBar() {
    const doc = document.documentElement;
    const max = doc.scrollHeight - doc.clientHeight;
    const pct = max > 0 ? (doc.scrollTop / max) * 100 : 0;
    if (progressBar) progressBar.style.width = `${Math.min(100, Math.max(0, pct))}%`;
  }
  window.addEventListener('scroll', updateScrollBar, { passive: true });
  updateScrollBar();

  const revealEls = document.querySelectorAll('.reveal');
  if ('IntersectionObserver' in window) {
    const io = new IntersectionObserver(
      (entries) => {
        for (const entry of entries) {
          if (entry.isIntersecting) {
            entry.target.classList.add('is-visible');
            io.unobserve(entry.target);
          }
        }
      },
      { threshold: 0.12, rootMargin: '0px 0px -30px 0px' }
    );
    revealEls.forEach((el, idx) => {
      el.style.transitionDelay = `${Math.min((idx % 4) * 55, 180)}ms`;
      io.observe(el);
    });
  } else {
    revealEls.forEach((el) => el.classList.add('is-visible'));
  }

  /* ========================================================================
   * 2. MOBILE NAVIGATION DRAWER
   * ======================================================================== */
  const mobileBtn = document.getElementById('mobileMenuBtn');
  const mobileDrawer = document.getElementById('mobileDrawer');
  if (mobileBtn && mobileDrawer) {
    mobileBtn.addEventListener('click', () => {
      const open = mobileDrawer.classList.toggle('is-open');
      mobileDrawer.setAttribute('aria-hidden', String(!open));
    });
    mobileDrawer.querySelectorAll('a').forEach((link) => {
      link.addEventListener('click', () => {
        mobileDrawer.classList.remove('is-open');
        mobileDrawer.setAttribute('aria-hidden', 'true');
      });
    });
  }

  /* ========================================================================
   * 3. SUBTLE MAGNETIC PULL ON PRIMARY BUTTONS
   * ======================================================================== */
  const reduceMotion = window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  if (!reduceMotion) {
    document.querySelectorAll('.magnetic').forEach((el) => {
      el.addEventListener('mousemove', (e) => {
        const rect = el.getBoundingClientRect();
        const x = (e.clientX - rect.left - rect.width / 2) * 0.14;
        const y = (e.clientY - rect.top - rect.height / 2) * 0.18;
        el.style.transform = `translate(${x.toFixed(1)}px, ${y.toFixed(1)}px)`;
      });
      el.addEventListener('mouseleave', () => {
        el.style.transform = '';
      });
    });
  }

  /* ========================================================================
   * 4. LIVE INTERACTIVE MINI-LAB CONSOLE SIMULATOR (HERO)
   * ======================================================================== */
  const labWall = document.getElementById('labWall');
  const consoleLed = document.getElementById('consoleLed');
  const telMode = document.getElementById('telMode');
  const consoleStatusText = document.getElementById('consoleStatusText');
  const ctrlButtons = document.querySelectorAll('.ctrl-btn[data-sim]');

  const SIM_PCS = [
    { name: 'PC-01', os: 'WIN', appBars: [72, 48, 86] },
    { name: 'PC-02', os: 'WIN', appBars: [56, 82, 44] },
    { name: 'PC-03', os: 'WIN', appBars: [88, 60, 70] },
    { name: 'PC-04', os: 'PARDUS', appBars: [64, 78, 52] },
    { name: 'PC-05', os: 'WIN', appBars: [80, 42, 74] },
    { name: 'PC-06', os: 'WIN', appBars: [50, 90, 62] }
  ];

  const SIM_META = {
    idle: {
      badge: 'İZLEME AKTİF',
      badgeClass: '',
      ledClass: '',
      status: '6/6 öğrenci bilgisayarı alfabetik sırada canlı izleniyor. Yukarıdan herhangi bir komutu deneyin.'
    },
    broadcast: {
      badge: 'CANLI YAYIN • 30 FPS',
      badgeClass: 'is-hot',
      ledClass: 'is-live',
      status: 'WebRTC SFU yayını tüm ekranlarda en üst katmanda açıldı — öğrenci klavye ve fareleri kilitlendi.'
    },
    lock: {
      badge: '6 PC KİLİTLENDİ',
      badgeClass: 'is-hot',
      ledClass: 'is-live',
      status: 'Siyah kilit ekranı devreye alındı, gezinen kilit ikonu aktif ve öğrenci girişi durduruldu.'
    },
    mute: {
      badge: 'SES KISIK • 0%',
      badgeClass: 'is-hot',
      ledClass: 'is-live',
      status: 'Core Audio COM %0 kilidi ve klavye ses açma tuşu engeli tüm sınıfta uygulandı.'
    },
    message: {
      badge: 'MESAJ GÖNDERİLDİ',
      badgeClass: '',
      ledClass: '',
      status: 'Modern "ÖĞRETMENDEN MESAJ VAR" penceresi ve tıklanabilir etkinlik bağlantısı 6/6 PC\'de açıldı.'
    },
    deepfreeze: {
      badge: 'DEEP FREEZE • PASİF',
      badgeClass: 'is-ice',
      ledClass: 'is-ice',
      status: 'Bağlı Windows bilgisayarlarda C:\\Windows\\pasifyap.exe komutu onaylı olarak çalıştırıldı.'
    }
  };

  if (labWall) {
    labWall.innerHTML = SIM_PCS.map(
      (pc) => `
      <div class="pc-card">
        <div class="pc-head">
          <span class="pc-name">${pc.name}</span>
          <div class="pc-badges">
            <span class="pc-audio" data-audio-el>🔇</span>
            <span class="pc-os">${pc.os}</span>
          </div>
        </div>
        <div class="pc-screen">
          <div class="sim-desktop">
            <div class="sim-win">
              <div class="sim-win-bar"><i></i><i></i><i></i></div>
              <div class="sim-bars">
                <span style="width:${pc.appBars[0]}%"></span>
                <span style="width:${pc.appBars[1]}%"></span>
                <span style="width:${pc.appBars[2]}%"></span>
              </div>
            </div>
            <div class="sim-taskbar"></div>
          </div>

          <div class="sim-broadcast">
            <span class="sb-tag">● ÖĞRETMEN EKRANI</span>
            <div class="sb-lines"><span></span><span></span><span></span><span></span></div>
            <div class="sb-cursor"></div>
          </div>

          <div class="sim-lock">
            <div class="sim-lock-badge">
              <i>🔒</i>
              <span>EKRAN KİLİTLENDİ</span>
            </div>
          </div>

          <div class="sim-mute">
            <span class="sim-mute-pill">🔇 SES KISIK (0%)</span>
            <span class="sim-mute-sub">VOL+ TUŞU ENGELLİ</span>
          </div>

          <div class="sim-msg">
            <div class="sim-msg-card">
              <strong>ÖĞRETMENDEN MESAJ</strong>
              <p>Bugünkü Python etkinliğini açalım.</p>
              <span class="sim-msg-link">Bağlantıyı Aç ↗</span>
            </div>
          </div>

          <div class="sim-df">
            <span>❄️</span>
            <code>${pc.os === 'WIN' ? 'pasifyap.exe ✓' : 'Linux (Atlandı)'}</code>
          </div>
        </div>
      </div>
    `
    ).join('');

    let autoCycleTimer = null;
    let userInteracted = false;
    const autoOrder = ['idle', 'broadcast', 'lock', 'mute', 'message', 'deepfreeze'];
    let autoIdx = 0;

    function setSimState(state, fromUser = false) {
      if (fromUser) {
        userInteracted = true;
        if (autoCycleTimer) clearInterval(autoCycleTimer);
      }
      labWall.setAttribute('data-state', state);
      ctrlButtons.forEach((b) => b.classList.toggle('is-active', b.dataset.sim === state));

      const meta = SIM_META[state] || SIM_META.idle;
      if (telMode) {
        telMode.textContent = meta.badge;
        telMode.className = `tel-chip ${meta.badgeClass}`.trim();
      }
      if (consoleLed) {
        consoleLed.className = `hw-led ${meta.ledClass}`.trim();
      }
      if (consoleStatusText) {
        consoleStatusText.textContent = meta.status;
      }
    }

    ctrlButtons.forEach((btn) => {
      btn.addEventListener('click', () => setSimState(btn.dataset.sim, true));
    });

    // Gentle auto-showcase until the visitor clicks a control themselves
    if (!reduceMotion) {
      autoCycleTimer = setInterval(() => {
        if (userInteracted) return;
        autoIdx = (autoIdx + 1) % autoOrder.length;
        setSimState(autoOrder[autoIdx], false);
      }, 3600);
    }
  }

  /* ========================================================================
   * 5. HTML5 CANVAS WEBRTC SFU ZERO-REENCODE PACKET VISUALIZER
   * ======================================================================== */
  const canvas = document.getElementById('sfuCanvas');
  const pcRange = document.getElementById('pcCountRange');
  const pcCountVal = document.getElementById('pcCountVal');
  const sfuTabs = document.querySelectorAll('.sfu-tab[data-sfu-mode]');
  const metricCpu = document.getElementById('metricCpu');
  const metricLatency = document.getElementById('metricLatency');
  const metricReencode = document.getElementById('metricReencode');

  if (canvas && canvas.getContext) {
    const ctx = canvas.getContext('2d');
    let mode = 'lancast'; // 'lancast' | 'classic'
    let pcCount = Number(pcRange ? pcRange.value : 20);
    let packets = [];
    let tick = 0;

    function updateMetrics() {
      if (pcCountVal) pcCountVal.textContent = String(pcCount);
      if (mode === 'lancast') {
        const cpu = (2.8 + pcCount * 0.08).toFixed(1);
        metricCpu.textContent = `~${cpu}%`;
        metricCpu.className = 'm-value is-good';
        metricLatency.textContent = `${105 + Math.round(pcCount * 0.9)} ms`;
        metricLatency.className = 'm-value is-good';
        metricReencode.textContent = '0× (SIFIR)';
        metricReencode.className = 'm-value is-good';
      } else {
        const cpu = Math.min(99, Math.round(28 + pcCount * 2.4));
        metricCpu.textContent = `${cpu}% (DARBOĞAZ)`;
        metricCpu.className = 'm-value is-bad';
        metricLatency.textContent = `${950 + pcCount * 65} ms`;
        metricLatency.className = 'm-value is-bad';
        metricReencode.textContent = `${pcCount}× AĞIR KODLAMA`;
        metricReencode.className = 'm-value is-bad';
      }
    }

    sfuTabs.forEach((tab) => {
      tab.addEventListener('click', () => {
        mode = tab.dataset.sfuMode;
        sfuTabs.forEach((t) => t.classList.toggle('is-active', t === tab));
        packets = [];
        updateMetrics();
      });
    });

    if (pcRange) {
      pcRange.addEventListener('input', () => {
        pcCount = Number(pcRange.value);
        updateMetrics();
      });
    }

    updateMetrics();

    function getStudentNodes(w, h) {
      const cols = pcCount <= 12 ? 2 : 4;
      const rows = Math.ceil(pcCount / cols);
      const startX = w * 0.68;
      const areaW = w * 0.28;
      const startY = 48;
      const areaH = h - 96;
      const nodes = [];
      for (let i = 0; i < pcCount; i++) {
        const c = i % cols;
        const r = Math.floor(i / cols);
        const x = cols === 1 ? startX + areaW / 2 : startX + (c / (cols - 1)) * areaW;
        const y = rows === 1 ? h / 2 : startY + (r / (rows - 1)) * areaH;
        nodes.push({ x, y, label: `PC-${String(i + 1).padStart(2, '0')}` });
      }
      return nodes;
    }

    function drawRoundRect(x, y, w, h, r) {
      if (typeof ctx.roundRect === 'function') {
        ctx.roundRect(x, y, w, h, r);
        return;
      }
      ctx.moveTo(x + r, y);
      ctx.lineTo(x + w - r, y);
      ctx.quadraticCurveTo(x + w, y, x + w, y + r);
      ctx.lineTo(x + w, y + h - r);
      ctx.quadraticCurveTo(x + w, y + h, x + w - r, y + h);
      ctx.lineTo(x + r, y + h);
      ctx.quadraticCurveTo(x, y + h, x, y + h - r);
      ctx.lineTo(x, y + r);
      ctx.quadraticCurveTo(x, y, x + r, y);
      ctx.closePath();
    }

    function drawNodeBox(x, y, w, h, title, sub, accent) {
      ctx.save();
      ctx.fillStyle = '#151a21';
      ctx.strokeStyle = accent;
      ctx.lineWidth = 2;
      ctx.beginPath();
      drawRoundRect(x - w / 2, y - h / 2, w, h, 10);
      ctx.fill();
      ctx.stroke();

      ctx.fillStyle = '#ffffff';
      ctx.font = '700 13px "JetBrains Mono", monospace';
      ctx.textAlign = 'center';
      ctx.fillText(title, x, y - 4);

      ctx.fillStyle = '#9aa7b8';
      ctx.font = '500 10.5px "JetBrains Mono", monospace';
      ctx.fillText(sub, x, y + 14);
      ctx.restore();
    }

    function renderFrame() {
      const w = canvas.width;
      const h = canvas.height;
      ctx.clearRect(0, 0, w, h);

      // Background subtle engineering grid
      ctx.strokeStyle = 'rgba(255,255,255,0.04)';
      ctx.lineWidth = 1;
      for (let gx = 0; gx < w; gx += 44) {
        ctx.beginPath();
        ctx.moveTo(gx, 0);
        ctx.lineTo(gx, h);
        ctx.stroke();
      }
      for (let gy = 0; gy < h; gy += 44) {
        ctx.beginPath();
        ctx.moveTo(0, gy);
        ctx.lineTo(w, gy);
        ctx.stroke();
      }

      const teacher = { x: 130, y: h / 2 };
      const sfu = { x: w * 0.41, y: h / 2 };
      const students = getStudentNodes(w, h);

      if (mode === 'lancast') {
        // Teacher -> SFU single golden/orange stream
        ctx.strokeStyle = 'rgba(255, 77, 28, 0.55)';
        ctx.lineWidth = 3;
        ctx.beginPath();
        ctx.moveTo(teacher.x + 76, teacher.y);
        ctx.lineTo(sfu.x - 84, sfu.y);
        ctx.stroke();

        // Label on upstream
        ctx.fillStyle = '#ff8462';
        ctx.font = '700 11px "JetBrains Mono", monospace';
        ctx.textAlign = 'center';
        ctx.fillText('1× HAM RTP AKIŞI', (teacher.x + sfu.x) / 2, teacher.y - 14);

        // SFU -> Students clean parallel fan-out
        ctx.lineWidth = 1.1;
        ctx.strokeStyle = 'rgba(0, 184, 107, 0.25)';
        for (const st of students) {
          ctx.beginPath();
          ctx.moveTo(sfu.x + 84, sfu.y);
          ctx.bezierCurveTo(sfu.x + 165, sfu.y, st.x - 85, st.y, st.x - 16, st.y);
          ctx.stroke();
        }

        // Spawn smooth packets
        if (tick % 16 === 0) {
          packets.push({ stage: 'up', t: 0, speed: 0.032 });
        }

        const nextPackets = [];
        for (const p of packets) {
          p.t += p.speed;
          if (p.stage === 'up') {
            if (p.t >= 1) {
              // Fan out simultaneously to subset/all students
              for (let i = 0; i < students.length; i++) {
                if (students.length > 16 && i % 2 !== (tick / 16) % 2) continue;
                nextPackets.push({ stage: 'down', target: i, t: 0, speed: 0.026 });
              }
            } else {
              const px = teacher.x + 76 + (sfu.x - 84 - (teacher.x + 76)) * p.t;
              ctx.fillStyle = '#ff4d1c';
              ctx.beginPath();
              ctx.arc(px, teacher.y, 5.5, 0, Math.PI * 2);
              ctx.fill();
              nextPackets.push(p);
            }
          } else if (p.stage === 'down' && p.t < 1 && students[p.target]) {
            const st = students[p.target];
            const t = p.t;
            const p0x = sfu.x + 84;
            const p0y = sfu.y;
            const c1x = sfu.x + 165;
            const c1y = sfu.y;
            const c2x = st.x - 85;
            const c2y = st.y;
            const p3x = st.x - 16;
            const p3y = st.y;
            const u = 1 - t;
            const px = u * u * u * p0x + 3 * u * u * t * c1x + 3 * u * t * t * c2x + t * t * t * p3x;
            const py = u * u * u * p0y + 3 * u * u * t * c1y + 3 * u * t * t * c2y + t * t * t * p3y;

            ctx.fillStyle = '#00d97e';
            ctx.beginPath();
            ctx.arc(px, py, 3.4, 0, Math.PI * 2);
            ctx.fill();
            nextPackets.push(p);
          }
        }
        packets = nextPackets;

        drawNodeBox(teacher.x, teacher.y, 152, 64, 'ÖĞRETMEN PC', '1× KODLAMA • ~4% CPU', '#ff4d1c');
        drawNodeBox(sfu.x, sfu.y, 168, 72, 'GO WEBRTC SFU', 'ZERO-REENCODE KOPYALA', '#00b86b');
      } else {
        // Classic heavy 1-to-1 chaotic fan-out directly from overloaded Teacher PC
        ctx.lineWidth = 1.25;
        ctx.strokeStyle = 'rgba(248, 113, 113, 0.3)';
        for (const st of students) {
          ctx.beginPath();
          ctx.moveTo(teacher.x + 78, teacher.y);
          ctx.lineTo(st.x - 16, st.y);
          ctx.stroke();
        }

        if (tick % 9 === 0) {
          const target = Math.floor(Math.random() * students.length);
          packets.push({ stage: 'classic', target, t: 0, speed: 0.008 + Math.random() * 0.007 });
        }

        const nextPackets = [];
        for (const p of packets) {
          p.t += p.speed;
          if (p.t < 1 && students[p.target]) {
            const st = students[p.target];
            const px = teacher.x + 78 + (st.x - 16 - (teacher.x + 78)) * p.t;
            const py = teacher.y + (st.y - teacher.y) * p.t;
            ctx.fillStyle = '#f87171';
            ctx.beginPath();
            ctx.arc(px, py, 4, 0, Math.PI * 2);
            ctx.fill();
            nextPackets.push(p);
          }
        }
        packets = nextPackets;

        // Shake overloaded teacher box slightly
        const jitterX = Math.sin(tick * 0.7) * 1.5;
        drawNodeBox(teacher.x + jitterX, teacher.y, 160, 70, 'ÖĞRETMEN PC', `${pcCount}× AYRI SIKIŞTIRMA!`, '#ef4444');
      }

      // Draw student nodes
      for (const st of students) {
        ctx.fillStyle = '#18202a';
        ctx.strokeStyle = mode === 'lancast' ? 'rgba(0, 184, 107, 0.7)' : 'rgba(248, 113, 113, 0.55)';
        ctx.lineWidth = 1.4;
        ctx.beginPath();
        drawRoundRect(st.x - 16, st.y - 12, 54, 24, 5);
        ctx.fill();
        ctx.stroke();

        ctx.fillStyle = '#dbe4f0';
        ctx.font = '600 9.5px "JetBrains Mono", monospace';
        ctx.textAlign = 'center';
        ctx.fillText(st.label, st.x + 11, st.y + 3);
      }

      tick++;
      if (!reduceMotion) {
        requestAnimationFrame(renderFrame);
      }
    }

    renderFrame();
  }

  /* ========================================================================
   * 6. SETUP TABS & ONE-CLICK COPY WITH TOAST
   * ======================================================================== */
  const setupTabs = document.querySelectorAll('.setup-tab[data-setup]');
  const setupPanes = document.querySelectorAll('.setup-pane[data-pane]');

  setupTabs.forEach((tab) => {
    tab.addEventListener('click', () => {
      const target = tab.dataset.setup;
      setupTabs.forEach((t) => t.classList.toggle('is-active', t === tab));
      setupPanes.forEach((p) => p.classList.toggle('is-active', p.dataset.pane === target));
    });
  });

  const toastEl = document.getElementById('copyToast');
  let toastTimer = null;
  function showToast(msg) {
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.classList.add('is-show');
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => toastEl.classList.remove('is-show'), 2400);
  }

  document.querySelectorAll('.copy-btn[data-copy]').forEach((btn) => {
    btn.addEventListener('click', async () => {
      const val = btn.getAttribute('data-copy') || '';
      try {
        await navigator.clipboard.writeText(val);
        showToast(`Kopyalandı: ${val}`);
      } catch {
        const ta = document.createElement('textarea');
        ta.value = val;
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        ta.remove();
        showToast(`Kopyalandı: ${val}`);
      }
    });
  });
})();
