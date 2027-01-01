(() => {
  "use strict";

  const state = {
    mode: "diode", // diode, voltage, ohm, current, all
    connected: false,
    demo: false,
    hold: false,
    relActive: false,
    relOffset: 0,
    beepEnabled: true,
    graphPaused: false,
    minVal: null,
    maxVal: null,
    lastReading: null,
    config: null,
    profiles: [],
    activeProfileIdx: 0,
    selectedPinIdx: 0,
    graphData: [],
    maxGraphPoints: 180,
    firmwareText: "",
  };

  // ---- Web Audio Continuity Buzzer (Zero-latency PC Speaker Beep) ----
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
      buzzGain.gain.setTargetAtTime(0.08, audioCtx.currentTime, 0.01);
    } else if (buzzGain) {
      buzzGain.gain.setTargetAtTime(0.0001, audioCtx.currentTime, 0.012);
    }
  }

  function playCaptureChime() {
    if (!state.beepEnabled) return;
    ensureAudio();
    if (!audioCtx) return;
    const osc = audioCtx.createOscillator();
    const g = audioCtx.createGain();
    osc.type = "sine";
    osc.frequency.setValueAtTime(1180, audioCtx.currentTime);
    osc.frequency.exponentialRampToValueAtTime(1760, audioCtx.currentTime + 0.08);
    g.gain.setValueAtTime(0.08, audioCtx.currentTime);
    g.gain.exponentialRampToValueAtTime(0.001, audioCtx.currentTime + 0.11);
    osc.connect(g);
    g.connect(audioCtx.destination);
    osc.start();
    osc.stop(audioCtx.currentTime + 0.12);
  }

  // Unlock audio on first click/keypress
  window.addEventListener("pointerdown", ensureAudio, { once: true });
  window.addEventListener("keydown", ensureAudio, { once: true });

  // ---- DOM References ----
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

  // ---- API Calls ----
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
      if (prev && [...sel.options].some((o) => o.value === prev)) {
        sel.value = prev;
      } else if (data.ports && data.ports.length === 1) {
        sel.value = data.ports[0].port;
      }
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
    const st = await res.json();
    applyConnectionStatus(st);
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
      btnConn.classList.remove("btn-primary");
      btnConn.classList.add("btn-danger");
    } else if (state.connected) {
      badge.classList.add("online");
      text.textContent = `Connected: ${st.port}`;
      btnConn.textContent = "Disconnect";
      btnConn.classList.remove("btn-primary");
      btnConn.classList.add("btn-danger");
    } else {
      badge.classList.add("offline");
      text.textContent = "Disconnected";
      btnConn.textContent = "Connect";
      btnConn.classList.add("btn-primary");
      btnConn.classList.remove("btn-danger");
      setContinuityBeep(false);
    }

    $("flagINA").classList.toggle("hidden", !st.has_ina219);
  }

  async function toggleConnect() {
    if (state.connected) {
      const res = await fetch("/api/disconnect", { method: "POST" });
      const data = await res.json();
      applyConnectionStatus(data.status || {});
      return;
    }
    const port = $("portSelect").value;
    if (!port) {
      showAlert("COM Port ကို အရင်ရွေးပေးပါ (ESP32-S3 ကို USB-C ကြိုးထိုးပြီး 🔄 နှိပ်ပါ)။");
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
    const data = await res.json();
    applyConnectionStatus(data.status);
    resetStats();
    showAlert("Demo Mode ဖွင့်လိုက်ပါပြီ — ဖုန်းပြင် စမ်းသပ်တန်ဖိုးများ ၄ စက္ကန့်တစ်ခါ ပြောင်းပြပါမယ်။", false);
  }

  // ---- Mode & Controls ----
  function setMode(mode) {
    state.mode = mode;
    document.querySelectorAll(".mode-btn").forEach((b) => {
      b.classList.toggle("active", b.dataset.mode === mode);
    });
    const isAll = mode === "all";
    $("singleDisplayWrap").classList.toggle("hidden", isAll);
    $("allInOneWrap").classList.toggle("hidden", !isAll);
    state.relActive = false;
    state.relOffset = 0;
    $("flagRel").classList.add("hidden");
    $("btnRel").classList.remove("btn-active");
    resetStats();
    state.graphData = [];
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

  // ---- Reading Render ----
  function getPrimaryNumeric(r) {
    switch (state.mode) {
      case "diode":
        return r.diode_open ? null : r.diode_v;
      case "voltage":
        return r.voltage_v;
      case "ohm":
        return r.resistance_ol ? null : r.resistance_ohm;
      case "current":
        return r.current_ma;
      default:
        return r.voltage_v;
    }
  }

  function renderReading(r) {
    state.lastReading = r;
    $("calLiveRawV").textContent = `${r.raw_v_mv.toFixed(1)} mV`;
    $("flagINA").classList.toggle("hidden", !r.has_ina219);

    // Board tab live pill
    $("boardLiveDiode").textContent = r.diode_open
      ? "OL"
      : `${r.diode_v.toFixed(3)} V (${r.diode_status})`;

    // Hardware BOOT button capture event from ESP32-S3
    if (r.capture_btn) {
      captureCurrentToPin();
    }

    // Continuity beep active in Diode / Ohm / All mode
    if (state.mode === "diode" || state.mode === "ohm" || state.mode === "all") {
      setContinuityBeep(r.continuity || r.diode_status === "SHORT");
    } else {
      setContinuityBeep(false);
    }

    if (state.hold) return;

    // Update All-in-One cards
    $("allDiodeVal").textContent = r.diode_open ? "OL" : `${r.diode_v.toFixed(3)} V`;
    $("allDiodeTag").textContent = r.diode_tag;
    $("miniDiode").style.borderColor =
      r.diode_status === "SHORT" ? "#ef4444" : r.diode_status === "GOOD" ? "#10b981" : "#233252";

    $("allVoltVal").textContent = `${r.voltage_v.toFixed(2)} V`;
    $("allVoltTag").textContent = r.volt_tag;

    const ohmFmt = formatOhm(r.resistance_ohm);
    $("allOhmVal").textContent = r.resistance_ol ? "OL" : `${ohmFmt.val} ${ohmFmt.unit}`;
    $("allOhmTag").textContent = r.continuity ? "🔊 CONTINUITY / SHORT!" : `Raw: ${r.raw_d_mv.toFixed(0)} mV`;

    $("allCurrVal").textContent =
      Math.abs(r.current_ma) >= 1000
        ? `${(r.current_ma / 1000).toFixed(3)} A`
        : `${r.current_ma.toFixed(1)} mA`;
    $("allCurrTag").textContent = `${r.power_w.toFixed(2)} W · ${r.current_tag}`;

    if (state.mode === "all") return;

    const lcd = $("lcdCard");
    lcd.classList.remove("state-idle", "state-short", "state-good", "state-warn", "state-ol");
    $("batteryBox").classList.add("hidden");

    const diag = $("lcdDiagBadge");
    diag.className = "diag-badge";

    let displayVal = "---";
    let displayUnit = "";
    let subText = "";
    let secText = "--";
    let barPct = 0;
    let ticks = ["0", "25%", "50%", "75%", "100%"];
    let plotVal = null;

    if (state.mode === "diode") {
      $("lcdModeLabel").textContent = "DIODE MODE (REVERSE BIAS · ဖုန်းဘုတ် GR စစ်)";
      $("graphTitle").textContent = "Live Diode Drop Waveform (V)";
      ticks = ["0.0V", "0.5V", "1.0V", "2.0V", "3.0V"];

      if (r.diode_open) {
        displayVal = "OL";
        displayUnit = "V";
        lcd.classList.add("state-ol");
        diag.classList.add("idle");
        barPct = 100;
        plotVal = 3.0;
      } else {
        const val = state.relActive ? r.diode_v - state.relOffset : r.diode_v;
        displayVal = val.toFixed(3);
        displayUnit = "V";
        barPct = Math.min(100, Math.max(0, (r.diode_v / 3.0) * 100));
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
      subText = `${r.diode_mv.toFixed(0)} mV · GPIO5 Raw: ${r.raw_d_mv.toFixed(1)} mV`;
      secText = r.resistance_ol ? "OL Ω" : `${ohmFmt.val} ${ohmFmt.unit}`;

    } else if (state.mode === "voltage") {
      $("lcdModeLabel").textContent = "DC VOLTAGE (0V – 33V · Battery / VBUS / Rails)";
      $("graphTitle").textContent = "Live DC Voltage Waveform (V)";
      ticks = ["0V", "5V", "12V", "20V", "33V"];

      const val = state.relActive ? r.voltage_v - state.relOffset : r.voltage_v;
      displayVal = val.toFixed(2);
      displayUnit = "V";
      barPct = Math.min(100, Math.max(0, (r.voltage_v / 33.0) * 100));
      plotVal = val;
      diag.textContent = r.volt_tag;
      subText = `GPIO4 Raw: ${r.raw_v_mv.toFixed(1)} mV`;
      secText = `${(r.voltage_v * 1000).toFixed(0)} mV`;

      if (r.volt_level === "danger") {
        lcd.classList.add("state-short");
        diag.classList.add("short");
      } else if (r.volt_level === "warn") {
        lcd.classList.add("state-warn");
        diag.classList.add("warn");
      } else if (r.volt_level === "ok") {
        lcd.classList.add("state-good");
        diag.classList.add("good");
      } else {
        lcd.classList.add("state-idle");
        diag.classList.add("idle");
      }

      if (r.battery_pct >= 0) {
        $("batteryBox").classList.remove("hidden");
        const lvl = $("batteryLevel");
        lvl.style.width = `${r.battery_pct}%`;
        lvl.style.background = r.battery_pct < 20 ? "#ef4444" : r.battery_pct < 50 ? "#f59e0b" : "#10b981";
        $("batteryText").textContent = `Li-Ion Phone Battery: ${r.battery_pct}% (${r.voltage_v.toFixed(2)} V)`;
      }

    } else if (state.mode === "ohm") {
      $("lcdModeLabel").textContent = "RESISTANCE & CONTINUITY (Ω + BEEP)";
      $("graphTitle").textContent = "Live Resistance Plot (Ω)";
      ticks = ["0Ω", "50Ω", "500Ω", "2kΩ", "10kΩ"];

      if (r.resistance_ol) {
        displayVal = "OL";
        displayUnit = "Ω";
        lcd.classList.add("state-ol");
        diag.classList.add("idle");
        diag.textContent = "Open Circuit (>15kΩ / မထောက်ထား)";
        barPct = 100;
        plotVal = 10000;
      } else {
        displayVal = ohmFmt.val;
        displayUnit = ohmFmt.unit;
        barPct = Math.min(100, (Math.log10(Math.max(1, r.resistance_ohm)) / 4.2) * 100);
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
      subText = `Diode Eq: ${r.diode_v.toFixed(3)} V · GPIO5 Raw: ${r.raw_d_mv.toFixed(1)} mV`;
      secText = r.continuity ? "BEEP!" : "OK";

    } else if (state.mode === "current") {
      $("lcdModeLabel").textContent = r.has_ina219
        ? "DC CURRENT & POWER (INA219 Precision)"
        : "DC CURRENT & POWER (GPIO6 Shunt · Phone Boot Curve)";
      $("graphTitle").textContent = "Live Boot Current Curve (mA)";
      ticks = ["0mA", "500mA", "1.0A", "1.5A", "2.5A"];

      const val = state.relActive ? r.current_ma - state.relOffset : r.current_ma;
      if (Math.abs(val) >= 1000) {
        displayVal = (val / 1000).toFixed(3);
        displayUnit = "A";
      } else {
        displayVal = val.toFixed(1);
        displayUnit = "mA";
      }
      barPct = Math.min(100, Math.max(0, (Math.abs(r.current_ma) / 2500.0) * 100));
      plotVal = val;
      diag.textContent = r.current_tag;
      subText = `Power: ${r.power_w.toFixed(2)} W · Shunt Raw: ${r.raw_i_mv.toFixed(1)} mV`;
      secText = `${r.power_w.toFixed(2)} W`;

      if (r.current_ma >= 1800) {
        lcd.classList.add("state-short");
        diag.classList.add("short");
      } else if (r.current_ma >= 30) {
        lcd.classList.add("state-good");
        diag.classList.add("good");
      } else {
        lcd.classList.add("state-idle");
        diag.classList.add("idle");
      }
    }

    $("lcdValue").textContent = displayVal;
    $("lcdUnit").textContent = displayUnit;
    $("lcdSubValue").textContent = subText;
    $("statSecondary").textContent = secText;
    $("bargraphFill").style.width = `${barPct}%`;
    $("bargraphTicks").innerHTML = ticks.map((t) => `<span>${t}</span>`).join("");

    // Track Min/Max
    const num = getPrimaryNumeric(r);
    if (num !== null) {
      const adj = state.relActive ? num - state.relOffset : num;
      if (state.minVal === null || adj < state.minVal) state.minVal = adj;
      if (state.maxVal === null || adj > state.maxVal) state.maxVal = adj;
      const dec = state.mode === "diode" ? 3 : state.mode === "current" ? 1 : 2;
      $("statMin").textContent = state.minVal.toFixed(dec);
      $("statMax").textContent = state.maxVal.toFixed(dec);
    }

    // Push to Live Graph
    if (!state.graphPaused && plotVal !== null) {
      state.graphData.push(plotVal);
      if (state.graphData.length > state.maxGraphPoints) {
        state.graphData.shift();
      }
      drawGraph();
    }
  }

  // ---- Canvas Live Oscilloscope / Boot Curve Graph ----
  function drawGraph() {
    const canvas = $("waveCanvas");
    const ctx = canvas.getContext("2d");
    const w = canvas.width;
    const h = canvas.height;
    ctx.clearRect(0, 0, w, h);

    // Background grid
    ctx.strokeStyle = "rgba(148,163,184,0.12)";
    ctx.lineWidth = 1;
    for (let i = 1; i < 5; i++) {
      const y = (h / 5) * i;
      ctx.beginPath();
      ctx.moveTo(0, y);
      ctx.lineTo(w, y);
      ctx.stroke();
    }
    for (let i = 1; i < 10; i++) {
      const x = (w / 10) * i;
      ctx.beginPath();
      ctx.moveTo(x, 0);
      ctx.lineTo(x, h);
      ctx.stroke();
    }

    const data = state.graphData;
    if (data.length < 2) return;

    let minY = Math.min(...data);
    let maxY = Math.max(...data);
    if (maxY - minY < 0.2) {
      minY = Math.max(0, minY - 0.1);
      maxY = maxY + 0.1;
    } else {
      const pad = (maxY - minY) * 0.12;
      minY = Math.max(0, minY - pad);
      maxY = maxY + pad;
    }

    const unit =
      state.mode === "current" ? "mA" : state.mode === "ohm" ? "Ω" : "V";
    $("legendRange").textContent = `Y-Axis: ${minY.toFixed(2)} – ${maxY.toFixed(2)} ${unit}`;

    // Stroke color per mode
    const color =
      state.mode === "diode"
        ? "#10b981"
        : state.mode === "voltage"
        ? "#38bdf8"
        : state.mode === "current"
        ? "#f59e0b"
        : "#a855f7";

    // Area fill
    ctx.beginPath();
    data.forEach((v, idx) => {
      const x = (idx / (state.maxGraphPoints - 1)) * w;
      const y = h - ((v - minY) / (maxY - minY)) * (h - 24) - 12;
      if (idx === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    });
    const lastX = ((data.length - 1) / (state.maxGraphPoints - 1)) * w;
    ctx.lineTo(lastX, h);
    ctx.lineTo(0, h);
    ctx.closePath();
    ctx.fillStyle = color + "22";
    ctx.fill();

    // Main waveform line
    ctx.beginPath();
    data.forEach((v, idx) => {
      const x = (idx / (state.maxGraphPoints - 1)) * w;
      const y = h - ((v - minY) / (maxY - minY)) * (h - 24) - 12;
      if (idx === 0) ctx.moveTo(x, y);
      else ctx.lineTo(x, y);
    });
    ctx.strokeStyle = color;
    ctx.lineWidth = 2.4;
    ctx.stroke();

    // Axis labels
    ctx.fillStyle = "#94a3b8";
    ctx.font = "11px monospace";
    ctx.fillText(`${maxY.toFixed(2)} ${unit}`, 8, 16);
    ctx.fillText(`${minY.toFixed(2)} ${unit}`, 8, h - 6);
  }

  // ---- Board Check (Golden Board Pin Compare) ----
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
    if (pin.measured_v === null || pin.measured_v === undefined) {
      return { cls: "res-wait", text: "Pending" };
    }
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
    if (!prof) {
      tbody.innerHTML = "";
      return;
    }
    tbody.innerHTML = "";
    prof.pins.forEach((pin, idx) => {
      const tr = document.createElement("tr");
      if (idx === state.selectedPinIdx) tr.classList.add("selected-row");
      const res = evaluatePin(pin);
      const measText = pin.measured_ol
        ? "OL"
        : pin.measured_v !== null && pin.measured_v !== undefined
        ? `${pin.measured_v.toFixed(3)} V`
        : "--";

      tr.innerHTML = `
        <td>${idx + 1}</td>
        <td><strong>${escapeHtml(pin.name)}</strong></td>
        <td style="font-family:var(--font-mono)">${pin.min_v.toFixed(2)} – ${pin.max_v.toFixed(2)} V</td>
        <td style="font-family:var(--font-mono);font-weight:700">${measText}</td>
        <td><span class="res-badge ${res.cls}">${res.text}</span></td>
        <td style="color:var(--muted)">${escapeHtml(pin.note || "")}</td>
        <td>
          <button class="btn btn-sm btn-green btn-cap-row" data-idx="${idx}">📸</button>
          <button class="btn btn-sm btn-dark btn-del-row" data-idx="${idx}">✕</button>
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
        captureCurrentToPin();
      });
    });
    tbody.querySelectorAll(".btn-del-row").forEach((btn) => {
      btn.addEventListener("click", () => {
        const i = Number(btn.dataset.idx);
        prof.pins.splice(i, 1);
        saveProfiles();
        renderPinTable();
      });
    });
  }

  function captureCurrentToPin() {
    const r = state.lastReading;
    const prof = state.profiles[state.activeProfileIdx];
    if (!r || !prof || prof.pins.length === 0) {
      showAlert("Capture ယူဖို့ ESP32-S3 ချိတ် (သို့ Demo ဖွင့်) ထားပါ။");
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
    playCaptureChime();
    showAlert(`Captured ${pin.name}: ${pin.measured_ol ? "OL" : pin.measured_v.toFixed(3) + " V"}`, false);
    if (idx + 1 < prof.pins.length) {
      state.selectedPinIdx = idx + 1;
    }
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
    const blob = new Blob([csv], { type: "text/csv;charset=utf-8;" });
    const a = document.createElement("a");
    a.href = URL.createObjectURL(blob);
    a.download = `${prof.id || "board-check"}-report.csv`;
    a.click();
  }

  // ---- Calibration Form ----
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
    } else {
      showAlert("Calibration save မအောင်မြင်ပါ။");
    }
  }

  function autoCalibrateVoltage() {
    const known = Number($("calKnownVolt").value);
    const r = state.lastReading;
    if (!known || known <= 0.2) {
      showAlert("တကယ့် Known Voltage (ဥပမာ 5.00) ကို ထည့်ပေးပါ။");
      return;
    }
    if (!r || r.raw_v_mv < 20) {
      showAlert("GPIO4 Voltage Probe မှာ DC Voltage ထောက်ထားပြီး ESP32 ချိတ်ထားရပါမယ်။");
      return;
    }
    const r2 = Number($("calR2").value) || 10000;
    const rawV = r.raw_v_mv / 1000.0;
    const targetRatio = known / rawV;
    const newR1 = Math.round(r2 * (targetRatio - 1));
    if (newR1 < 1000 || newR1 > 1000000) {
      showAlert("တွက်ထွက်လာတဲ့ R1 တန်ဖိုး ပုံမှန်မဟုတ်ပါ — Probe ချိတ်ဆက်မှု ပြန်စစ်ပါ။");
      return;
    }
    $("calR1").value = newR1;
    $("calVoltOffset").value = 0;
    saveCalibration();
  }

  // ---- Firmware Loader ----
  async function loadFirmwareSource() {
    try {
      const res = await fetch("/api/firmware.ino");
      state.firmwareText = await res.text();
      $("firmwareCode").textContent = state.firmwareText;
    } catch {
      $("firmwareCode").textContent = "Firmware source load failed.";
    }
  }

  // ---- SSE Real-Time Stream ----
  function startStream() {
    const es = new EventSource("/api/stream");
    es.onmessage = (ev) => {
      try {
        const reading = JSON.parse(ev.data);
        renderReading(reading);
      } catch {}
    };
    es.onerror = () => {
      // EventSource automatically reconnects
    };
  }

  function escapeHtml(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({
      "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;",
    })[c]);
  }

  // ---- Bind Events ----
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

    $("btnHold").addEventListener("click", () => {
      state.hold = !state.hold;
      $("flagHold").classList.toggle("hidden", !state.hold);
      $("btnHold").classList.toggle("btn-active", state.hold);
      if (state.hold) setContinuityBeep(false);
    });

    $("btnRel").addEventListener("click", () => {
      if (!state.relActive && state.lastReading) {
        const val = getPrimaryNumeric(state.lastReading);
        if (val !== null) {
          state.relActive = true;
          state.relOffset = val;
        }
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

    $("btnQuickCapture").addEventListener("click", captureCurrentToPin);
    $("btnCaptureNext").addEventListener("click", captureCurrentToPin);

    $("btnGraphPause").addEventListener("click", () => {
      state.graphPaused = !state.graphPaused;
      $("btnGraphPause").textContent = state.graphPaused ? "▶ Resume" : "⏸ Pause";
    });
    $("btnGraphClear").addEventListener("click", () => {
      state.graphData = [];
      drawGraph();
    });
    $("btnGraphSave").addEventListener("click", () => {
      const a = document.createElement("a");
      a.href = $("waveCanvas").toDataURL("image/png");
      a.download = `mym-multimeter-${state.mode}-${Date.now()}.png`;
      a.click();
    });

    // Board Check events
    $("profileSelect").addEventListener("change", (e) => {
      state.activeProfileIdx = Number(e.target.value) || 0;
      state.selectedPinIdx = 0;
      renderPinTable();
    });

    $("btnNewProfile").addEventListener("click", () => {
      const name = prompt("ဖုန်းမော်ဒယ် / Board အမည် ထည့်ပါ (ဥပမာ iPhone 13 PM / Redmi Note 12):");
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
      renderProfileSelect();
      renderPinTable();
      saveProfiles();
    });

    $("btnAddPin").addEventListener("click", () => {
      const prof = state.profiles[state.activeProfileIdx];
      if (!prof) return;
      const name = prompt("Pin / Rail အမည် ထည့်ပါ (ဥပမာ PP_VDD_BOOST):");
      if (!name || !name.trim()) return;
      const minV = Number(prompt("Expected Min Diode (V):", "0.30")) || 0.30;
      const maxV = Number(prompt("Expected Max Diode (V):", "0.70")) || 0.70;
      const note = prompt("မှတ်ချက် (optional):", "") || "";
      prof.pins.push({
        id: "pin-" + Date.now(),
        name: name.trim(),
        min_v: minV,
        max_v: maxV,
        note,
      });
      renderPinTable();
      saveProfiles();
    });

    $("btnClearMeasurements").addEventListener("click", () => {
      const prof = state.profiles[state.activeProfileIdx];
      if (!prof) return;
      prof.pins.forEach((p) => {
        p.measured_v = null;
        p.measured_ol = false;
      });
      state.selectedPinIdx = 0;
      renderPinTable();
      saveProfiles();
    });

    $("btnExportCSV").addEventListener("click", exportBoardCSV);

    // Calibration events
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
        showAlert("Firmware code ကို Copy ကူးပြီးပါပြီ!", false);
      } catch {
        showAlert("Copy မရပါ — Download .ino ခလုတ်ကို သုံးပါ။");
      }
    });

    // Global Keyboard Shortcuts (ignore while typing in inputs)
    window.addEventListener("keydown", (e) => {
      if (["INPUT", "TEXTAREA", "SELECT"].includes(document.activeElement.tagName)) return;
      if (e.key === "1") setMode("diode");
      else if (e.key === "2") setMode("voltage");
      else if (e.key === "3") setMode("ohm");
      else if (e.key === "4") setMode("current");
      else if (e.key === "5") setMode("all");
      else if (e.code === "Space") {
        e.preventDefault();
        $("btnHold").click();
      } else if (e.key.toLowerCase() === "r") {
        $("btnRel").click();
      } else if (e.key.toLowerCase() === "m") {
        $("btnToggleBeep").click();
      } else if (e.key.toLowerCase() === "c") {
        captureCurrentToPin();
      }
    });
  }

  // Heartbeat & Clean Exit on Window Close
  setInterval(() => fetch("/api/ping").catch(() => {}), 15000);
  window.addEventListener("beforeunload", () => {
    setContinuityBeep(false);
    if (navigator.sendBeacon) navigator.sendBeacon("/api/bye");
  });

  // Boot
  bindEvents();
  refreshPorts();
  loadConfig();
  loadStatus();
  loadFirmwareSource();
  startStream();
})();
