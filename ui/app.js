(() => {
  "use strict";

  const state = {
    mode: "diode", // diode, analog, power, ohm, all
    connected: false,
    demo: false,
    hold: false,
    relActive: false,
    relOffset: 0,
    beepEnabled: true,
    graphPaused: false,
    autoTriggerEnabled: true,
    autoBoardCapture: false,
    minVal: null,
    maxVal: null,
    dualVMax: 0,
    dualIMax: 0,
    lastReading: null,
    config: null,
    profiles: [],
    activeProfileIdx: 0,
    selectedPinIdx: 0,
    graphData: [],
    dualVData: [],
    dualIData: [],
    maxGraphPoints: 180,
    firmwareText: "",
    // Smooth damped needle animation values
    smoothVolt: 0,
    smoothCurr: 0,
  };

  // ---- Web Audio Continuity Buzzer + JTX Auto-Trigger Chime ----
  let audioCtx = null;
  let buzzOsc = null;
  let buzzGain = null;
  let isBuzzing = false;

  function ensureAudio() {
    if (!audioCtx) {
      const Ctx = window.AudioContext || window.webkitAudioContext;
      if (Ctx) audioCtx = new Ctx();
    }
    if (audioCtx && audioCtx.state === "suspended") {
      audioCtx.resume().catch(() => {});
    }
  }

  function setContinuityBeep(on) {
    const shouldBuzz = Boolean(on && state.beepEnabled && !state.hold);
    if (shouldBuzz === isBuzzing) return;
    isBuzzing = shouldBuzz;
    if (!audioCtx) {
      if (!shouldBuzz) return;
      ensureAudio();
    }
    if (!audioCtx) return;

    if (shouldBuzz) {
      if (!buzzOsc) {
        buzzOsc = audioCtx.createOscillator();
        buzzGain = audioCtx.createGain();
        buzzOsc.type = "square";
        buzzOsc.frequency.value = 2650;
        buzzGain.gain.value = 0.0001;
        buzzOsc.connect(buzzGain);
        buzzGain.connect(audioCtx.destination);
        buzzOsc.start();
      }
      buzzGain.gain.setTargetAtTime(0.075, audioCtx.currentTime, 0.01);
    } else if (buzzGain) {
      buzzGain.gain.setTargetAtTime(0.0001, audioCtx.currentTime, 0.012);
    }
  }

  function playTriggerChime(isShort = false) {
    if (!state.beepEnabled) return;
    ensureAudio();
    if (!audioCtx) return;
    const osc = audioCtx.createOscillator();
    const g = audioCtx.createGain();
    osc.type = "sine";
    if (isShort) {
      osc.frequency.setValueAtTime(880, audioCtx.currentTime);
      osc.frequency.exponentialRampToValueAtTime(440, audioCtx.currentTime + 0.09);
    } else {
      osc.frequency.setValueAtTime(1250, audioCtx.currentTime);
      osc.frequency.exponentialRampToValueAtTime(1850, audioCtx.currentTime + 0.07);
    }
    g.gain.setValueAtTime(0.07, audioCtx.currentTime);
    g.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.1);
    osc.connect(g);
    g.connect(audioCtx.destination);
    osc.start();
    osc.stop(audioCtx.currentTime + 0.11);
  }

  window.addEventListener("pointerdown", ensureAudio, { once: true });
  window.addEventListener("keydown", ensureAudio, { once: true });

  const $ = (id) => document.getElementById(id);

  function showAlert(msg, isError = true) {
    const el = $("alertBanner");
    if (!msg) {
      el.classList.add("hidden");
      return;
    }
    el.textContent = msg;
    el.style.background = isError ? "rgba(239,68,68,0.16)" : "rgba(16,185,129,0.16)";
    el.style.borderColor = isError ? "rgba(239,68,68,0.55)" : "rgba(16,185,129,0.55)";
    el.style.color = isError ? "#fecaca" : "#a7f3d0";
    el.classList.remove("hidden");
    setTimeout(() => el.classList.add("hidden"), 4500);
  }

  // ---- API Helpers ----
  async function refreshPorts() {
    try {
      const res = await fetch("/api/ports");
      const data = await res.json();
      const sel = $("portSelect");
      const prev = sel.value || data.last_port || "";
      sel.innerHTML = `<option value="">-- COM Port ရွေးပါ --</option>`;
      (data.ports || []).forEach((p) => {
        const opt = document.createElement("option");
        opt.value = p.port;
        opt.textContent = p.description ? `${p.port} — ${p.description}` : p.port;
        sel.appendChild(opt);
      });
      if (prev && [...sel.options].some((o) => o.value === prev)) sel.value = prev;
      else if (data.ports && data.ports.length === 1) sel.value = data.ports[0].port;
    } catch (err) {
      showAlert("COM Port ရှာမရပါ: " + err.message);
    }
  }

  async function loadConfig() {
    const res = await fetch("/api/config");
    const cfg = await res.json();
    state.config = cfg.calibration;
    state.beepEnabled = cfg.calibration.audio_beep !== false;
    state.profiles = cfg.board_profiles || [];
    fillCalibrationForm(cfg.calibration);
    updateBeepUI();
    renderProfileSelect();
    renderPinTable();
  }

  async function loadStatus() {
    const res = await fetch("/api/status");
    applyConnectionStatus(await res.json());
  }

  function applyConnectionStatus(st) {
    state.connected = Boolean(st.connected);
    state.demo = Boolean(st.demo);

    const badge = $("statusBadge");
    const text = $("statusText");
    const btnConn = $("btnConnect");

    badge.classList.remove("online", "demo", "offline");
    if (state.connected && state.demo) {
      badge.classList.add("demo");
      text.textContent = "DEMO MODE";
      btnConn.textContent = "Disconnect";
      btnConn.classList.replace("btn-primary", "btn-danger");
    } else if (state.connected) {
      badge.classList.add("online");
      text.textContent = `Connected: ${st.port}`;
      btnConn.textContent = "Disconnect";
      btnConn.classList.replace("btn-primary", "btn-danger");
    } else {
      badge.classList.add("offline");
      text.textContent = "Disconnected";
      btnConn.textContent = "Connect";
      btnConn.classList.remove("btn-danger");
      btnConn.classList.add("btn-primary");
      setContinuityBeep(false);
    }
    updateSensorChips(st.ina_type || 0, Boolean(st.has_ads1115));
  }

  function updateSensorChips(inaType, hasAds) {
    const chips = [];
    if (inaType === 2) chips.push(`<span class="s-chip">INA226 16-bit</span>`);
    else if (inaType === 1) chips.push(`<span class="s-chip">INA219</span>`);
    if (hasAds) chips.push(`<span class="s-chip">ADS1115 16-bit</span>`);
    $("sensorChips").innerHTML = chips.join("");
  }

  async function toggleConnect() {
    if (state.connected) {
      const res = await fetch("/api/disconnect", { method: "POST" });
      applyConnectionStatus((await res.json()).status || {});
      return;
    }
    const port = $("portSelect").value;
    if (!port) {
      showAlert("COM Port ကို အရင်ရွေးပေးပါ (ESP32-S3 USB-C ထိုးပြီး 🔄 နှိပ်ပါ)။");
      return;
    }
    try {
      const res = await fetch("/api/connect", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ port, baud: 115200 }),
      });
      const data = await res.json();
      if (!res.ok || !data.ok) {
        showAlert("ချိတ်ဆက်မရပါ: " + (data.error || "Unknown error"));
        return;
      }
      applyConnectionStatus(data.status);
      resetStats();
      showAlert(`${port} ချိတ်ဆက်ပြီးပါပြီ!`, false);
    } catch (err) {
      showAlert("Connect error: " + err.message);
    }
  }

  async function startDemo() {
    const res = await fetch("/api/demo", { method: "POST" });
    applyConnectionStatus((await res.json()).status || {});
    resetStats();
    showAlert("JTX A9 Demo Mode ဖွင့်လိုက်ပါပြီ — Diode Auto-Trigger, Analog Needle, Power mAh အကုန် စမ်းကြည့်နိုင်ပါပြီ!", false);
  }

  // ---- Transparent Floating HUD Overlay Controls ----
  async function openOverlay() {
    const opacity = Number($("mainOpSlider").value) / 100;
    const topmost = $("chkTopmost").checked;
    const click_through = $("chkClickThrough").checked;
    const res = await fetch("/api/overlay/open", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ opacity, topmost, click_through }),
    });
    const data = await res.json();
    if (data.ok) {
      $("overlayBar").classList.remove("hidden");
      showAlert("🪟 Borneo / ZXW Transparent HUD ဖွင့်ပြီးပါပြီ — Opacity Slider နဲ့ အကြည်နှုန်း ညှိနိုင်ပါတယ်!", false);
    } else {
      showAlert("Floating HUD ဖွင့်မရပါ — Edge သို့ Chrome ရှိရန် လိုအပ်ပါသည်။");
    }
  }

  function pushOverlayStyle() {
    const opacity = Number($("mainOpSlider").value) / 100;
    $("mainOpVal").textContent = `${Math.round(opacity * 100)}%`;
    fetch("/api/overlay/style", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({
        opacity,
        topmost: $("chkTopmost").checked,
        click_through: $("chkClickThrough").checked,
      }),
    }).catch(() => {});
  }

  // ---- Mode Switching ----
  function setMode(mode) {
    state.mode = mode;
    document.querySelectorAll(".mode-btn").forEach((b) => {
      b.classList.toggle("active", b.dataset.mode === mode);
    });
    $("viewDiodeOhm").classList.toggle("hidden", !(mode === "diode" || mode === "ohm"));
    $("viewAnalog").classList.toggle("hidden", mode !== "analog");
    $("viewPower").classList.toggle("hidden", mode !== "power");
    $("viewAll").classList.toggle("hidden", mode !== "all");
    $("historyStripWrap").classList.toggle("hidden", mode !== "diode");

    state.relActive = false;
    state.relOffset = 0;
    $("flagRel").classList.add("hidden");
    $("btnRel").classList.remove("btn-active");
    resetStats();
    state.graphData = [];

    if (mode === "analog") {
      drawAnalogGauge("voltGaugeCanvas", state.smoothVolt, 24, "V", "DC VOLTAGE", 2);
      drawAnalogGauge("currGaugeCanvas", state.smoothCurr, state.smoothCurr > 500 ? 3000 : 500, "mA", "DC CURRENT", 1);
      drawDualGraph();
    }
    if (state.lastReading) renderReading(state.lastReading);
  }

  function resetStats() {
    state.minVal = null;
    state.maxVal = null;
    $("statMin").textContent = "--";
    $("statMax").textContent = "--";
    $("statRel").textContent = state.relActive ? state.relOffset.toFixed(3) : "0.000";
  }

  function updateBeepUI() {
    const flag = $("flagBeep");
    if (state.beepEnabled) {
      flag.textContent = "🔊 BEEP ON";
      flag.className = "flag flag-ok";
    } else {
      flag.textContent = "🔇 MUTED";
      flag.className = "flag flag-muted";
      setContinuityBeep(false);
    }
  }

  function formatOhm(ohm) {
    if (ohm < 0) return { val: "OL", unit: "Ω" };
    if (ohm >= 1000) return { val: (ohm / 1000).toFixed(2), unit: "kΩ" };
    return { val: ohm.toFixed(1), unit: "Ω" };
  }

  function formatTimer(sec) {
    const s = Math.max(0, Math.floor(sec || 0));
    const h = Math.floor(s / 3600);
    const m = Math.floor((s % 3600) / 60);
    const r = s % 60;
    return `${String(h).padStart(3, "0")}:${String(m).padStart(2, "0")}:${String(r).padStart(2, "0")}`;
  }

  // ---- Render Reading ----
  function renderAutoHistory(hist, flashNewest) {
    const container = $("autoHistoryStrip");
    const slots = [];
    for (let i = 0; i < 8; i++) {
      const h = hist && hist[i];
      if (h) {
        const cls = `hist-slot ${h.status}${i === 0 && flashNewest ? " newest" : ""}`;
        slots.push(`<div class="${cls}" title="${h.status}">${h.v.toFixed(3)}</div>`);
      } else {
        slots.push(`<div class="hist-slot empty">0.000</div>`);
      }
    }
    container.innerHTML = slots.join("");
  }

  function renderReading(r) {
    state.lastReading = r;
    $("calLiveRawV").textContent = `${r.raw_v_mv.toFixed(1)} mV`;
    updateSensorChips(r.ina_type || 0, Boolean(r.has_ads1115));

    // Board Check live pill
    $("boardLiveDiode").textContent = r.diode_open ? "OPEN" : `${r.diode_v.toFixed(3)} V (${r.diode_status})`;

    // Auto-Trigger event!
    if (r.auto_triggered) {
      playTriggerChime(r.diode_status === "SHORT");
      if (state.autoBoardCapture) {
        captureCurrentToPin(true);
      }
    }
    // Hardware BOOT button capture
    if (r.capture_btn) {
      captureCurrentToPin(false);
    }

    // PC Speaker Continuity Buzzer in Diode / Ohm / All modes
    if (state.mode === "diode" || state.mode === "ohm" || state.mode === "all") {
      setContinuityBeep(r.continuity || r.diode_status === "SHORT");
    } else {
      setContinuityBeep(false);
    }

    if (state.hold) return;

    // Update dual waveform history continuously
    if (r.voltage_v > state.dualVMax) state.dualVMax = r.voltage_v;
    if (r.current_ma > state.dualIMax) state.dualIMax = r.current_ma;
    state.dualVData.push(r.voltage_v);
    state.dualIData.push(r.current_ma);
    if (state.dualVData.length > state.maxGraphPoints) state.dualVData.shift();
    if (state.dualIData.length > state.maxGraphPoints) state.dualIData.shift();

    // Smooth needle targets
    state.smoothVolt = state.smoothVolt * 0.65 + r.voltage_v * 0.35;
    state.smoothCurr = state.smoothCurr * 0.65 + Math.abs(r.current_ma) * 0.35;

    // ---- MODE 2: Analog Gauges + Dual Oscilloscope ----
    if (state.mode === "analog") {
      $("analogVoltTag").textContent = r.volt_tag;
      $("analogCurrTag").textContent = r.current_tag;
      $("dualVMax").textContent = `${state.dualVMax.toFixed(2)} V`;
      $("dualIMax").textContent = `${state.dualIMax.toFixed(1)} mA`;
      $("dualPwr").textContent = `${r.power_w.toFixed(2)} W`;
      $("dualMah").textContent = `${r.mah.toFixed(1)} mAh`;

      const vScale = r.voltage_v > 12 ? 33 : r.voltage_v > 6 ? 15 : 6;
      const iScale = Math.abs(r.current_ma) > 500 ? 2500 : 500;
      drawAnalogGauge("voltGaugeCanvas", state.smoothVolt, vScale, "V", `RANGE 0–${vScale}V`, 2);
      drawAnalogGauge("currGaugeCanvas", state.smoothCurr, iScale, "mA", `RANGE 0–${iScale}mA`, 1);
      drawDualGraph();
      return;
    }

    // ---- MODE 3: Power / mAh Analyzer ----
    if (state.mode === "power") {
      $("pwrVolt").textContent = `${r.voltage_v.toFixed(3).padStart(6, "0")}V`;
      $("pwrAmp").textContent = `${(Math.abs(r.current_ma) / 1000.0).toFixed(3).padStart(6, "0")}A`;
      $("pwrWatt").textContent = `${r.power_w.toFixed(3).padStart(6, "0")}W`;
      $("pwrTimer").textContent = formatTimer(r.timer_sec);
      $("pwrMah").textContent = r.mah.toFixed(1).padStart(7, "0");
      $("pwrMwh").textContent = r.mwh.toFixed(1).padStart(7, "0");

      const tag = $("pwrRailTag");
      tag.textContent = `${r.volt_tag} · ${r.current_tag}`;
      tag.className = "diag-badge " + (r.volt_level === "danger" ? "short" : r.volt_level === "warn" ? "warn" : "good");

      if (r.battery_pct >= 0) {
        $("pwrBatteryBox").classList.remove("hidden");
        $("pwrBattLevel").style.width = `${r.battery_pct}%`;
        $("pwrBattLevel").style.background = r.battery_pct < 20 ? "#ef4444" : r.battery_pct < 50 ? "#f59e0b" : "#10b981";
        $("pwrBattText").textContent = `Li-Ion Phone Battery: ${r.battery_pct}% (${r.voltage_v.toFixed(2)}V)`;
      } else {
        $("pwrBatteryBox").classList.add("hidden");
      }
      $("btnEnergyToggle").textContent = r.energy_running ? "⏸ Pause Timer" : "▶ Resume Timer";
      return;
    }

    // ---- MODE 5: All-in-One ----
    const ohmFmt = formatOhm(r.resistance_ohm);
    if (state.mode === "all") {
      $("allDiodeVal").textContent = r.diode_open ? "OPEN" : `${r.diode_v.toFixed(3)} V`;
      $("allDiodeTag").textContent = r.diode_tag;
      $("miniDiode").style.borderColor = r.diode_status === "SHORT" ? "#ef4444" : r.diode_status === "GOOD" ? "#10b981" : "#233354";

      $("allVoltVal").textContent = `${r.voltage_v.toFixed(2)} V`;
      $("allVoltTag").textContent = r.volt_tag;

      $("allOhmVal").textContent = r.resistance_ol ? "OL" : `${ohmFmt.val} ${ohmFmt.unit}`;
      $("allOhmTag").textContent = r.continuity ? "🔊 CONTINUITY / SHORT!" : `Raw: ${r.raw_d_mv.toFixed(0)} mV`;

      $("allCurrVal").textContent = Math.abs(r.current_ma) >= 1000
        ? `${(r.current_ma / 1000).toFixed(3)} A`
        : `${r.current_ma.toFixed(1)} mA`;
      $("allCurrTag").textContent = `${r.power_w.toFixed(2)}W · ${r.mah.toFixed(1)}mAh`;
      return;
    }

    // ---- MODE 1 (JTX Diode Auto-Trigger) & MODE 4 (Ohm / Beep) ----
    const lcd = $("lcdCard");
    lcd.classList.remove("state-short", "state-good", "state-warn", "state-ol");
    const diag = $("lcdDiagBadge");
    diag.className = "diag-badge";

    $("flagSource").textContent = `Source ~${(r.source_ma || 3.3).toFixed(1)}mA · ${((state.config && state.config.v_3v3) || 3.3).toFixed(2)}V`;
    renderAutoHistory(r.auto_history, r.auto_triggered);

    let displayVal = "OPEN";
    let displayUnit = "";
    let plotVal = null;
    let numVal = null;

    if (state.mode === "diode") {
      $("lcdModeLabel").textContent = "Diode ⏄";
      $("graphTitle").textContent = "High-Speed Diode Waveform (JTX A9 Auto-Trigger)";

      if (r.diode_open) {
        displayVal = "OPEN";
        displayUnit = "";
        lcd.classList.add("state-ol");
        diag.classList.add("idle");
        plotVal = 3.0;
      } else {
        const val = state.relActive ? r.diode_v - state.relOffset : r.diode_v;
        displayVal = val.toFixed(3);
        displayUnit = "V";
        numVal = val;
        plotVal = val;
        if (r.diode_status === "SHORT") {
          lcd.classList.add("state-short");
          diag.classList.add("short");
        } else if (r.diode_status === "GOOD") {
          lcd.classList.add("state-good");
          diag.classList.add("good");
        } else {
          lcd.classList.add("state-warn");
          diag.classList.add("warn");
        }
      }
      diag.textContent = r.diode_tag;
      $("lcdSubValue").textContent = `${r.diode_mv.toFixed(0)} mV · GPIO5 Raw: ${r.raw_d_mv.toFixed(1)} mV`;
      $("statOhmEq").textContent = r.resistance_ol ? "OL Ω" : `${ohmFmt.val} ${ohmFmt.unit}`;
    } else {
      $("lcdModeLabel").textContent = "Ohm / Beep Ω";
      $("graphTitle").textContent = "Live Resistance Plot (Ω)";
      if (r.resistance_ol) {
        displayVal = "OL";
        displayUnit = "Ω";
        lcd.classList.add("state-ol");
        diag.classList.add("idle");
        diag.textContent = "Open Circuit (>15kΩ / မထောက်ထား)";
        plotVal = 10000;
      } else {
        displayVal = ohmFmt.val;
        displayUnit = ohmFmt.unit;
        numVal = r.resistance_ohm;
        plotVal = r.resistance_ohm;
        if (r.continuity) {
          lcd.classList.add("state-short");
          diag.classList.add("short");
          diag.textContent = "🔊 CONTINUITY BEEP! (Short / တိုက်ရိုက်ဆက်နေ)";
        } else {
          lcd.classList.add("state-good");
          diag.classList.add("good");
          diag.textContent = "Resistance Measured";
        }
      }
      $("lcdSubValue").textContent = `Diode Eq: ${r.diode_v.toFixed(3)} V · GPIO5 Raw: ${r.raw_d_mv.toFixed(1)} mV`;
      $("statOhmEq").textContent = r.continuity ? "SHORT!" : "OK";
    }

    $("lcdValue").textContent = displayVal;
    $("lcdUnit").textContent = displayUnit;

    if (numVal !== null) {
      if (state.minVal === null || numVal < state.minVal) state.minVal = numVal;
      if (state.maxVal === null || numVal > state.maxVal) state.maxVal = numVal;
      const dec = state.mode === "diode" ? 3 : 1;
      $("statMin").textContent = state.minVal.toFixed(dec);
      $("statMax").textContent = state.maxVal.toFixed(dec);
    }

    if (!state.graphPaused && plotVal !== null) {
      state.graphData.push(plotVal);
      if (state.graphData.length > state.maxGraphPoints) state.graphData.shift();
      drawSingleGraph();
    }
  }

  // ---- Canvas Analog Pointer Gauge (JTX A9 Rainbow Arc Style) ----
  function drawAnalogGauge(canvasId, value, maxVal, unit, subtitle, decimals) {
    const canvas = $(canvasId);
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    const w = canvas.width;
    const h = canvas.height;
    ctx.clearRect(0, 0, w, h);

    const cx = w / 2;
    const cy = h - 24;
    const radius = Math.min(w * 0.41, h * 0.72);
    const startAng = Math.PI * 1.08;
    const endAng = Math.PI * 1.92;
    const span = endAng - startAng;

    // Background arc segments (Green -> Yellow -> Red like JTX A9)
    const segs = [
      { f0: 0.0, f1: 0.55, col: "#22c55e" },
      { f0: 0.55, f1: 0.80, col: "#f59e0b" },
      { f0: 0.80, f1: 1.0, col: "#ef4444" },
    ];
    segs.forEach((s) => {
      ctx.beginPath();
      ctx.arc(cx, cy, radius, startAng + span * s.f0, startAng + span * s.f1);
      ctx.strokeStyle = s.col;
      ctx.lineWidth = 10;
      ctx.stroke();
    });

    // Tick marks & numbers
    ctx.font = "11px monospace";
    ctx.fillStyle = "#94a3b8";
    ctx.textAlign = "center";
    const steps = 5;
    for (let i = 0; i <= steps; i++) {
      const frac = i / steps;
      const ang = startAng + span * frac;
      const x1 = cx + Math.cos(ang) * (radius - 13);
      const y1 = cy + Math.sin(ang) * (radius - 13);
      const x2 = cx + Math.cos(ang) * (radius - 4);
      const y2 = cy + Math.sin(ang) * (radius - 4);
      ctx.beginPath();
      ctx.moveTo(x1, y1);
      ctx.lineTo(x2, y2);
      ctx.strokeStyle = "#cbd5e1";
      ctx.lineWidth = 2;
      ctx.stroke();

      const lx = cx + Math.cos(ang) * (radius + 17);
      const ly = cy + Math.sin(ang) * (radius + 17) + 4;
      const lbl = (maxVal * frac).toFixed(maxVal >= 100 ? 0 : 1);
      ctx.fillText(lbl, lx, ly);
    }

    // Center digital readout box (blue JTX A9 style)
    const boxW = 128, boxH = 34;
    ctx.fillStyle = "#172554";
    ctx.strokeStyle = "#3b82f6";
    ctx.lineWidth = 1.8;
    ctx.fillRect(cx - boxW / 2, cy - 68, boxW, boxH);
    ctx.strokeRect(cx - boxW / 2, cy - 68, boxW, boxH);

    ctx.fillStyle = "#f8fafc";
    ctx.font = "bold 20px monospace";
    ctx.fillText(`${value.toFixed(decimals)} ${unit}`, cx, cy - 44);

    ctx.fillStyle = "#64748b";
    ctx.font = "10px sans-serif";
    ctx.fillText(subtitle, cx, cy - 18);

    // Needle pointer
    const ratio = Math.min(1, Math.max(0, value / maxVal));
    const nAng = startAng + span * ratio;
    ctx.beginPath();
    ctx.moveTo(cx, cy);
    ctx.lineTo(cx + Math.cos(nAng) * (radius - 16), cy + Math.sin(nAng) * (radius - 16));
    ctx.strokeStyle = "#f8fafc";
    ctx.lineWidth = 3;
    ctx.stroke();

    ctx.beginPath();
    ctx.arc(cx, cy, 7, 0, Math.PI * 2);
    ctx.fillStyle = "#38bdf8";
    ctx.fill();
  }

  // ---- Dual-Channel Oscilloscope (Voltage + Current) ----
  function drawDualGraph() {
    const canvas = $("dualWaveCanvas");
    if (!canvas) return;
    const ctx = canvas.getContext("2d");
    const w = canvas.width;
    const h = canvas.height;
    ctx.clearRect(0, 0, w, h);

    // Grid
    ctx.strokeStyle = "rgba(148,163,184,0.13)";
    ctx.lineWidth = 1;
    for (let i = 1; i < 6; i++) {
      const y = (h / 6) * i;
      ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(w, y); ctx.stroke();
    }
    for (let i = 1; i < 12; i++) {
      const x = (w / 12) * i;
      ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, h); ctx.stroke();
    }

    const vArr = state.dualVData;
    const iArr = state.dualIData;
    if (vArr.length < 2) return;

    const maxV = Math.max(6, ...vArr) * 1.1;
    const maxI = Math.max(250, ...iArr) * 1.15;

    // Voltage curve (Cyan)
    ctx.beginPath();
    vArr.forEach((v, idx) => {
      const x = (idx / (state.maxGraphPoints - 1)) * w;
      const y = h - (v / maxV) * (h - 26) - 13;
      if (idx === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = "#38bdf8";
    ctx.lineWidth = 2.2;
    ctx.stroke();

    // Current curve (Emerald Green)
    ctx.beginPath();
    iArr.forEach((c, idx) => {
      const x = (idx / (state.maxGraphPoints - 1)) * w;
      const y = h - (Math.abs(c) / maxI) * (h - 26) - 13;
      if (idx === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = "#10b981";
    ctx.lineWidth = 2.4;
    ctx.stroke();

    // Left (V) & Right (mA) Axis labels
    ctx.font = "11px monospace";
    ctx.fillStyle = "#38bdf8";
    ctx.fillText(`${maxV.toFixed(1)} V`, 8, 16);
    ctx.fillText("0.0 V", 8, h - 6);

    ctx.fillStyle = "#10b981";
    const rightTxt = `${maxI.toFixed(0)} mA`;
    ctx.fillText(rightTxt, w - ctx.measureText(rightTxt).width - 8, 16);
    ctx.fillText("0 mA", w - 38, h - 6);
  }

  // ---- Single Waveform Graph ----
  function drawSingleGraph() {
    const canvas = $("waveCanvas");
    const ctx = canvas.getContext("2d");
    const w = canvas.width;
    const h = canvas.height;
    ctx.clearRect(0, 0, w, h);

    ctx.strokeStyle = "rgba(148,163,184,0.12)";
    ctx.lineWidth = 1;
    for (let i = 1; i < 5; i++) {
      const y = (h / 5) * i;
      ctx.beginPath(); ctx.moveTo(0, y); ctx.lineTo(w, y); ctx.stroke();
    }
    for (let i = 1; i < 10; i++) {
      const x = (w / 10) * i;
      ctx.beginPath(); ctx.moveTo(x, 0); ctx.lineTo(x, h); ctx.stroke();
    }

    const data = state.graphData;
    if (data.length < 2) return;

    let minY = Math.min(...data);
    let maxY = Math.max(...data);
    if (maxY - minY < 0.2) { minY = Math.max(0, minY - 0.1); maxY += 0.1; }
    else { const pad = (maxY - minY) * 0.12; minY = Math.max(0, minY - pad); maxY += pad; }

    const unit = state.mode === "ohm" ? "Ω" : "V";
    $("legendRange").textContent = `Y-Axis: ${minY.toFixed(2)} – ${maxY.toFixed(2)} ${unit}`;
    const color = state.mode === "diode" ? "#f59e0b" : "#a855f7";

    ctx.beginPath();
    data.forEach((v, idx) => {
      const x = (idx / (state.maxGraphPoints - 1)) * w;
      const y = h - ((v - minY) / (maxY - minY)) * (h - 24) - 12;
      if (idx === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    const lastX = ((data.length - 1) / (state.maxGraphPoints - 1)) * w;
    ctx.lineTo(lastX, h); ctx.lineTo(0, h); ctx.closePath();
    ctx.fillStyle = color + "24"; ctx.fill();

    ctx.beginPath();
    data.forEach((v, idx) => {
      const x = (idx / (state.maxGraphPoints - 1)) * w;
      const y = h - ((v - minY) / (maxY - minY)) * (h - 24) - 12;
      if (idx === 0) ctx.moveTo(x, y); else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = color; ctx.lineWidth = 2.4; ctx.stroke();

    ctx.fillStyle = "#94a3b8"; ctx.font = "11px monospace";
    ctx.fillText(`${maxY.toFixed(2)} ${unit}`, 8, 16);
    ctx.fillText(`${minY.toFixed(2)} ${unit}`, 8, h - 6);
  }

  // ---- Board Check ----
  function renderProfileSelect() {
    const sel = $("profileSelect");
    sel.innerHTML = "";
    state.profiles.forEach((p, idx) => {
      const opt = document.createElement("option");
      opt.value = idx;
      opt.textContent = p.name;
      sel.appendChild(opt);
    });
    if (state.activeProfileIdx >= state.profiles.length) state.activeProfileIdx = 0;
    sel.value = state.activeProfileIdx;
  }

  function evaluatePin(pin) {
    if (pin.measured_ol) return { cls: "res-warn", text: "OL (OPEN)" };
    if (pin.measured_v === null || pin.measured_v === undefined) return { cls: "res-wait", text: "Pending" };
    const v = pin.measured_v;
    const shortV = ((state.config && state.config.diode_short_mv) || 60) / 1000.0;
    if (v <= shortV) return { cls: "res-short", text: "SHORT!" };
    if (v < pin.min_v) return { cls: "res-warn", text: "LOW / LEAK" };
    if (v > pin.max_v) return { cls: "res-warn", text: "HIGH" };
    return { cls: "res-pass", text: "PASS ✓" };
  }

  function renderPinTable() {
    const tbody = $("pinTableBody");
    const prof = state.profiles[state.activeProfileIdx];
    if (!prof) { tbody.innerHTML = ""; return; }
    tbody.innerHTML = "";
    prof.pins.forEach((pin, idx) => {
      const tr = document.createElement("tr");
      if (idx === state.selectedPinIdx) tr.classList.add("selected-row");
      const res = evaluatePin(pin);
      const measText = pin.measured_ol ? "OL" : pin.measured_v != null ? `${pin.measured_v.toFixed(3)} V` : "--";
      tr.innerHTML = `
        <td>${idx + 1}</td>
        <td><strong>${escapeHtml(pin.name)}</strong></td>
        <td style="font-family:var(--font-mono)">${pin.min_v.toFixed(2)} – ${pin.max_v.toFixed(2)} V</td>
        <td style="font-family:var(--font-mono);font-weight:700">${measText}</td>
        <td><span class="res-badge ${res.cls}">${res.text}</span></td>
        <td style="color:var(--muted)">${escapeHtml(pin.note || "")}</td>
        <td>
          <button class="btn btn-xs btn-green btn-cap-row" data-idx="${idx}">📸</button>
          <button class="btn btn-xs btn-dark btn-del-row" data-idx="${idx}">✕</button>
        </td>
      `;
      tr.addEventListener("click", (e) => {
        if (e.target.closest("button")) return;
        state.selectedPinIdx = idx;
        renderPinTable();
      });
      tbody.appendChild(tr);
    });
    tbody.querySelectorAll(".btn-cap-row").forEach((btn) => {
      btn.addEventListener("click", () => {
        state.selectedPinIdx = Number(btn.dataset.idx);
        captureCurrentToPin(false);
      });
    });
    tbody.querySelectorAll(".btn-del-row").forEach((btn) => {
      btn.addEventListener("click", () => {
        prof.pins.splice(Number(btn.dataset.idx), 1);
        saveProfiles();
        renderPinTable();
      });
    });
  }

  function captureCurrentToPin(silentAlert) {
    const r = state.lastReading;
    const prof = state.profiles[state.activeProfileIdx];
    if (!r || !prof || prof.pins.length === 0) {
      if (!silentAlert) showAlert("Capture ယူဖို့ ESP32-S3 ချိတ် (သို့ Demo ဖွင့်) ထားပါ။");
      return;
    }
    const idx = Math.min(state.selectedPinIdx, prof.pins.length - 1);
    const pin = prof.pins[idx];
    if (r.diode_open) {
      pin.measured_ol = true;
      pin.measured_v = null;
    } else {
      pin.measured_ol = false;
      pin.measured_v = Number(r.diode_v.toFixed(3));
    }
    if (!silentAlert) {
      playTriggerChime(r.diode_status === "SHORT");
      showAlert(`Captured ${pin.name}: ${pin.measured_ol ? "OL" : pin.measured_v.toFixed(3) + " V"}`, false);
    }
    if (idx + 1 < prof.pins.length) state.selectedPinIdx = idx + 1;
    renderPinTable();
    saveProfiles();
  }

  async function saveProfiles() {
    await fetch("/api/profiles", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(state.profiles),
    }).catch(() => {});
  }

  function exportBoardCSV() {
    const prof = state.profiles[state.activeProfileIdx];
    if (!prof) return;
    const rows = [["Pin", "Min_V", "Max_V", "Measured", "Result", "Note"]];
    prof.pins.forEach((p) => {
      const ev = evaluatePin(p);
      const m = p.measured_ol ? "OL" : p.measured_v != null ? p.measured_v.toFixed(3) : "";
      rows.push([p.name, p.min_v.toFixed(2), p.max_v.toFixed(2), m, ev.text, p.note || ""]);
    });
    const csv = rows.map((r) => r.map((c) => `"${String(c).replace(/"/g, '""')}"`).join(",")).join("\n");
    const a = document.createElement("a");
    a.href = URL.createObjectURL(new Blob([csv], { type: "text/csv;charset=utf-8;" }));
    a.download = `${prof.id || "board-check"}-report.csv`;
    a.click();
  }

  // ---- Calibration ----
  function fillCalibrationForm(c) {
    $("calR1").value = c.r1_ohm;
    $("calR2").value = c.r2_ohm;
    $("calRRef").value = c.r_ref_ohm;
    $("calV3v3").value = c.v_3v3;
    $("calShunt").value = c.r_shunt_ohm;
    $("calVoltOffset").value = c.volt_offset_v;
    $("calDiodeOffset").value = c.diode_offset_mv;
    $("calContOhm").value = c.cont_ohm;
    $("calShortMv").value = c.diode_short_mv;
    $("calLowMv").value = c.diode_low_mv;
    $("calOpenMv").value = c.diode_open_mv;
    $("calAudioBeep").checked = c.audio_beep !== false;
    $("calHwBuzzer").checked = c.hw_buzzer !== false;
  }

  async function saveCalibration() {
    const cal = {
      r1_ohm: Number($("calR1").value) || 100000,
      r2_ohm: Number($("calR2").value) || 10000,
      r_ref_ohm: Number($("calRRef").value) || 1000,
      v_3v3: Number($("calV3v3").value) || 3.3,
      r_shunt_ohm: Number($("calShunt").value) || 1.0,
      volt_offset_v: Number($("calVoltOffset").value) || 0,
      diode_offset_mv: Number($("calDiodeOffset").value) || 0,
      curr_offset_ma: 0,
      cont_ohm: Number($("calContOhm").value) || 50,
      diode_short_mv: Number($("calShortMv").value) || 60,
      diode_low_mv: Number($("calLowMv").value) || 220,
      diode_high_mv: 950,
      diode_open_mv: Number($("calOpenMv").value) || 2850,
      audio_beep: $("calAudioBeep").checked,
      hw_buzzer: $("calHwBuzzer").checked,
    };
    const res = await fetch("/api/config", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(cal),
    });
    if (res.ok) {
      state.config = cal;
      state.beepEnabled = cal.audio_beep;
      updateBeepUI();
      showAlert("Calibration သိမ်းဆည်းပြီးပါပြီ!", false);
    }
  }

  function autoCalibrateVoltage() {
    const known = Number($("calKnownVolt").value);
    const r = state.lastReading;
    if (!known || known <= 0.2 || !r || r.raw_v_mv < 20) {
      showAlert("GPIO4 Voltage Probe မှာ တိကျတဲ့ Volt ထောက်ပြီး တန်ဖိုးထည့်ပါ။");
      return;
    }
    const r2 = Number($("calR2").value) || 10000;
    const newR1 = Math.round(r2 * (known / (r.raw_v_mv / 1000.0) - 1));
    if (newR1 < 1000 || newR1 > 1000000) {
      showAlert("R1 တွက်ချက်မှု ပုံမှန်မဟုတ်ပါ — Probe ပြန်စစ်ပါ။");
      return;
    }
    $("calR1").value = newR1;
    $("calVoltOffset").value = 0;
    saveCalibration();
  }

  async function loadFirmwareSource() {
    try {
      const res = await fetch("/api/firmware.ino");
      state.firmwareText = await res.text();
      $("firmwareCode").textContent = state.firmwareText;
    } catch {}
  }

  function startStream() {
    const es = new EventSource("/api/stream");
    es.onmessage = (ev) => {
      try { renderReading(JSON.parse(ev.data)); } catch {}
    };
  }

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]);
  }

  function bindEvents() {
    document.querySelectorAll(".tab").forEach((t) => {
      t.addEventListener("click", () => {
        document.querySelectorAll(".tab").forEach((x) => x.classList.remove("active"));
        document.querySelectorAll(".tab-panel").forEach((p) => p.classList.remove("active"));
        t.classList.add("active");
        $("tab-" + t.dataset.tab).classList.add("active");
      });
    });

    document.querySelectorAll(".mode-btn").forEach((b) => {
      b.addEventListener("click", () => setMode(b.dataset.mode));
    });

    $("btnRefreshPorts").addEventListener("click", refreshPorts);
    $("btnConnect").addEventListener("click", toggleConnect);
    $("btnDemo").addEventListener("click", startDemo);
    $("btnFloatOverlay").addEventListener("click", openOverlay);
    $("btnCloseOverlay").addEventListener("click", () => {
      fetch("/api/overlay/close", { method: "POST" }).catch(() => {});
      $("overlayBar").classList.add("hidden");
    });
    $("mainOpSlider").addEventListener("input", pushOverlayStyle);
    $("chkTopmost").addEventListener("change", pushOverlayStyle);
    $("chkClickThrough").addEventListener("change", pushOverlayStyle);

    $("rateSelect").addEventListener("change", (e) => {
      fetch("/api/rate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ ms: Number(e.target.value) }),
      }).catch(() => {});
    });

    $("chkAutoTrigger").addEventListener("change", (e) => {
      state.autoTriggerEnabled = e.target.checked;
      $("autoTriggerPill").classList.toggle("off", !state.autoTriggerEnabled);
      fetch("/api/autotrigger", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ enabled: state.autoTriggerEnabled }),
      }).catch(() => {});
    });

    $("btnClearHistory").addEventListener("click", () => {
      fetch("/api/autotrigger", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ clear: true }),
      }).catch(() => {});
      renderAutoHistory([], false);
    });

    $("chkAutoBoardCapture").addEventListener("change", (e) => {
      state.autoBoardCapture = e.target.checked;
    });

    $("btnHold").addEventListener("click", () => {
      state.hold = !state.hold;
      $("flagHold").classList.toggle("hidden", !state.hold);
      $("btnHold").classList.toggle("btn-active", state.hold);
      if (state.hold) setContinuityBeep(false);
    });

    $("btnRel").addEventListener("click", () => {
      if (!state.relActive && state.lastReading && !state.lastReading.diode_open) {
        state.relActive = true;
        state.relOffset = state.lastReading.diode_v;
      } else {
        state.relActive = false;
        state.relOffset = 0;
      }
      $("flagRel").classList.toggle("hidden", !state.relActive);
      $("btnRel").classList.toggle("btn-active", state.relActive);
      $("statRel").textContent = state.relActive ? state.relOffset.toFixed(3) : "0.000";
    });

    $("btnResetStats").addEventListener("click", resetStats);
    $("btnToggleBeep").addEventListener("click", () => {
      state.beepEnabled = !state.beepEnabled;
      updateBeepUI();
    });
    $("btnQuickCapture").addEventListener("click", () => captureCurrentToPin(false));
    $("btnCaptureNext").addEventListener("click", () => captureCurrentToPin(false));

    $("btnGraphPause").addEventListener("click", () => {
      state.graphPaused = !state.graphPaused;
      $("btnGraphPause").textContent = state.graphPaused ? "▶ Resume" : "⏸ Pause";
    });
    $("btnGraphClear").addEventListener("click", () => { state.graphData = []; drawSingleGraph(); });
    $("btnGraphSave").addEventListener("click", () => {
      const a = document.createElement("a");
      a.href = $("waveCanvas").toDataURL("image/png");
      a.download = `mym-a9-${state.mode}-${Date.now()}.png`;
      a.click();
    });

    $("btnDualClear").addEventListener("click", () => {
      state.dualVData = []; state.dualIData = []; state.dualVMax = 0; state.dualIMax = 0;
      drawDualGraph();
    });
    $("btnDualSave").addEventListener("click", () => {
      const a = document.createElement("a");
      a.href = $("dualWaveCanvas").toDataURL("image/png");
      a.download = `mym-a9-dual-curve-${Date.now()}.png`;
      a.click();
    });

    $("btnEnergyToggle").addEventListener("click", () => {
      fetch("/api/energy/toggle", { method: "POST" }).catch(() => {});
    });
    $("btnEnergyReset").addEventListener("click", () => {
      fetch("/api/energy/reset", { method: "POST" }).catch(() => {});
      $("pwrMah").textContent = "00000.0";
      $("pwrMwh").textContent = "00000.0";
      $("pwrTimer").textContent = "000:00:00";
    });

    $("profileSelect").addEventListener("change", (e) => {
      state.activeProfileIdx = Number(e.target.value) || 0;
      state.selectedPinIdx = 0;
      renderPinTable();
    });
    $("btnNewProfile").addEventListener("click", () => {
      const name = prompt("ဖုန်းမော်ဒယ် / Board အမည် ထည့်ပါ:");
      if (!name || !name.trim()) return;
      state.profiles.push({
        id: name.toLowerCase().replace(/[^a-z0-9]+/g, "-"),
        name: name.trim(),
        pins: [
          { id: "p1", name: "VBAT (+)", min_v: 0.30, max_v: 0.65, note: "" },
          { id: "p2", name: "VPH_PWR", min_v: 0.28, max_v: 0.55, note: "" },
        ],
      });
      state.activeProfileIdx = state.profiles.length - 1;
      state.selectedPinIdx = 0;
      renderProfileSelect(); renderPinTable(); saveProfiles();
    });
    $("btnAddPin").addEventListener("click", () => {
      const prof = state.profiles[state.activeProfileIdx];
      if (!prof) return;
      const name = prompt("Pin / Rail အမည်:");
      if (!name || !name.trim()) return;
      const minV = Number(prompt("Expected Min Diode (V):", "0.30")) || 0.30;
      const maxV = Number(prompt("Expected Max Diode (V):", "0.70")) || 0.70;
      const note = prompt("မှတ်ချက်:", "") || "";
      prof.pins.push({ id: "pin-" + Date.now(), name: name.trim(), min_v: minV, max_v: maxV, note });
      renderPinTable(); saveProfiles();
    });
    $("btnClearMeasurements").addEventListener("click", () => {
      const prof = state.profiles[state.activeProfileIdx];
      if (!prof) return;
      prof.pins.forEach((p) => { p.measured_v = null; p.measured_ol = false; });
      state.selectedPinIdx = 0;
      renderPinTable(); saveProfiles();
    });
    $("btnExportCSV").addEventListener("click", exportBoardCSV);

    $("btnSaveCal").addEventListener("click", saveCalibration);
    $("btnAutoCalVolt").addEventListener("click", autoCalibrateVoltage);
    $("btnResetCal").addEventListener("click", () => {
      fillCalibrationForm({
        r1_ohm: 100000, r2_ohm: 10000, r_ref_ohm: 1000, v_3v3: 3.3,
        r_shunt_ohm: 1.0, volt_offset_v: 0, diode_offset_mv: 0,
        cont_ohm: 50, diode_short_mv: 60, diode_low_mv: 220, diode_open_mv: 2850,
        audio_beep: true, hw_buzzer: true,
      });
      saveCalibration();
    });

    $("btnCopyFw").addEventListener("click", async () => {
      try {
        await navigator.clipboard.writeText(state.firmwareText);
        showAlert("Firmware v2.0 code ကို Copy ကူးပြီးပါပြီ!", false);
      } catch {
        showAlert("Copy မရပါ — Download .ino ကို သုံးပါ။");
      }
    });

    window.addEventListener("keydown", (e) => {
      if (["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement.tagName)) return;
      if (e.key === "1") setMode("diode");
      else if (e.key === "2") setMode("analog");
      else if (e.key === "3") setMode("power");
      else if (e.key === "4") setMode("ohm");
      else if (e.key === "5") setMode("all");
      else if (e.code === "Space") { e.preventDefault(); $("btnHold").click(); }
      else if (e.key.toLowerCase() === "r") $("btnRel").click();
      else if (e.key.toLowerCase() === "m") $("btnToggleBeep").click();
      else if (e.key.toLowerCase() === "c") captureCurrentToPin(false);
      else if (e.key.toLowerCase() === "o") openOverlay();
    });
  }

  setInterval(() => fetch("/api/ping").catch(() => {}), 15000);
  window.addEventListener("beforeunload", () => {
    setContinuityBeep(false);
    if (navigator.sendBeacon) navigator.sendBeacon("/api/bye");
  });

  bindEvents();
  refreshPorts();
  loadConfig();
  loadStatus();
  loadFirmwareSource();
  startStream();
})();
