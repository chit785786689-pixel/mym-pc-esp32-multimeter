package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"
	"sync"
	"time"
)

type SerialPortInfo struct {
	Port        string `json:"port"`
	Description string `json:"description"`
}

// RawFrame matches the JSON line streamed by firmware/esp32s3_multimeter.ino v2.0
type RawFrame struct {
	VMv   float64 `json:"v_mv"`
	DMv   float64 `json:"d_mv"`
	IMv   float64 `json:"i_mv"`
	INA   int     `json:"ina"` // 0=none, 1=INA219, 2=INA226
	ADS   int     `json:"ads"` // 0=internal ADC1, 1=ADS1115 16-bit
	INAV  float64 `json:"ina_v"`
	INAMa float64 `json:"ina_ma"`
	Btn   int     `json:"btn"`
	Ms    uint64  `json:"ms"`
	Ready int     `json:"ready"`
	Pong  int     `json:"pong"`
	FW    string  `json:"fw"`
	Board string  `json:"board"`
	Rate  int     `json:"rate"`
}

// AutoTriggerEntry stores one automatically captured diode reading (JTX A9 History Strip)
type AutoTriggerEntry struct {
	ValueV float64 `json:"v"`
	Status string  `json:"status"` // SHORT, LOW, GOOD, HIGH
	Ts     int64   `json:"ts"`
}

// Reading is the calibrated, JTX-A9 / phone-repair-enriched measurement pushed to the UI
type Reading struct {
	TimestampMs int64   `json:"ts"`
	Connected   bool    `json:"connected"`
	Demo        bool    `json:"demo"`
	Port        string  `json:"port"`
	INAType     int     `json:"ina_type"`   // 0=none, 1=INA219, 2=INA226
	HasINA219   bool    `json:"has_ina219"` // backwards-compatible boolean (true if INA219 or INA226)
	HasADS1115  bool    `json:"has_ads1115"`
	RawVMv      float64 `json:"raw_v_mv"`
	RawDMv      float64 `json:"raw_d_mv"`
	RawIMv      float64 `json:"raw_i_mv"`

	VoltageV   float64 `json:"voltage_v"`
	VoltTag    string  `json:"volt_tag"`
	VoltLevel  string  `json:"volt_level"` // ok, warn, danger, idle
	BatteryPct int     `json:"battery_pct"`

	DiodeV      float64 `json:"diode_v"`
	DiodeMv     float64 `json:"diode_mv"`
	DiodeOpen   bool    `json:"diode_open"`
	DiodeStatus string  `json:"diode_status"` // SHORT, LOW, GOOD, HIGH, OL
	DiodeTag    string  `json:"diode_tag"`
	SourceMa    float64 `json:"source_ma"` // Diode test source current (~1-3mA)

	ResistanceOhm float64 `json:"resistance_ohm"`
	ResistanceOL  bool    `json:"resistance_ol"`
	Continuity    bool    `json:"continuity"`

	CurrentMa  float64 `json:"current_ma"`
	PowerW     float64 `json:"power_w"`
	CurrentTag string  `json:"current_tag"`

	// JTX A9 Power/Charging Integrator
	Mah           float64 `json:"mah"`
	Mwh           float64 `json:"mwh"`
	TimerSec      float64 `json:"timer_sec"`
	EnergyRunning bool    `json:"energy_running"`

	// JTX A9 Auto-Trigger Diode Scanner
	AutoTriggered bool               `json:"auto_triggered"`
	AutoHistory   []AutoTriggerEntry `json:"auto_history"`

	CaptureBtn bool `json:"capture_btn"`
}

type ConnectionStatus struct {
	Connected  bool   `json:"connected"`
	Demo       bool   `json:"demo"`
	Port       string `json:"port"`
	Baud       int    `json:"baud"`
	Firmware   string `json:"firmware"`
	Board      string `json:"board"`
	INAType    int    `json:"ina_type"`
	HasINA219  bool   `json:"has_ina219"`
	HasADS1115 bool   `json:"has_ads1115"`
	RateMs     int    `json:"rate_ms"`
	Error      string `json:"error"`
}

func ComputeReading(raw RawFrame, cal Calibration, port string, demo bool) Reading {
	r := Reading{
		TimestampMs: time.Now().UnixMilli(),
		Connected:   true,
		Demo:        demo,
		Port:        port,
		INAType:     raw.INA,
		HasINA219:   raw.INA > 0,
		HasADS1115:  raw.ADS == 1,
		RawVMv:      round2(raw.VMv),
		RawDMv:      round2(raw.DMv),
		RawIMv:      round2(raw.IMv),
		BatteryPct:  -1,
		CaptureBtn:  raw.Btn == 1,
	}

	// 1. DC Voltage calculation
	ratio := 11.0
	if cal.R2Ohm > 0 {
		ratio = (cal.R1Ohm + cal.R2Ohm) / cal.R2Ohm
	}
	vVal := (raw.VMv/1000.0)*ratio + cal.VoltOffsetV
	if raw.INA > 0 && raw.INAV > 0.08 && vVal < 0.08 {
		vVal = raw.INAV
	}
	if vVal < 0.01 {
		vVal = 0
	}
	r.VoltageV = round4(vVal)
	r.VoltTag, r.VoltLevel, r.BatteryPct = classifyPhoneVoltage(r.VoltageV)

	// 2. Diode Mode calculation (GPIO5 or ADS1115 A1 with R_ref pull-up to 3.3V)
	dMv := raw.DMv + cal.DiodeOffsetMv
	if dMv < 0 {
		dMv = 0
	}
	r.DiodeMv = round1(dMv)
	r.DiodeV = round3(dMv / 1000.0)

	vSup := cal.V3v3
	if vSup <= 0.5 {
		vSup = 3.30
	}
	if cal.RRefOhm > 0 {
		// Nominal short-circuit source current in mA (e.g. 3.3V / 2200 ohm = 1.5mA)
		r.SourceMa = round2((vSup / cal.RRefOhm) * 1000.0)
	}

	switch {
	case dMv >= cal.DiodeOpenMv:
		r.DiodeOpen = true
		r.DiodeStatus = "OL"
		r.DiodeTag = "OPEN (အဆက်ပြတ် / မထောက်ထား)"
	case dMv <= cal.DiodeShortMv:
		r.DiodeStatus = "SHORT"
		r.DiodeTag = "SHORT CIRCUIT! (ရှော့ဖြစ်နေသည်)"
	case dMv < cal.DiodeLowMv:
		r.DiodeStatus = "LOW"
		r.DiodeTag = "LOW / LEAKY (တန်ဖိုးနည်း — Cap/IC ယိုစိမ့်နိုင်)"
	case dMv <= cal.DiodeHighMv:
		r.DiodeStatus = "GOOD"
		r.DiodeTag = "NORMAL DIODE DROP (ပုံမှန် ကောင်းမွန်)"
	default:
		r.DiodeStatus = "HIGH"
		r.DiodeTag = "HIGH DROP / LED (တန်ဖိုးမြင့် — 1.0V+)"
	}

	// 3. Resistance & Continuity calculation
	vOut := dMv / 1000.0
	if r.DiodeOpen || vOut >= vSup-0.06 {
		r.ResistanceOL = true
		r.ResistanceOhm = -1
		r.Continuity = false
	} else {
		ohm := cal.RRefOhm * (vOut / (vSup - vOut))
		if ohm < 0 {
			ohm = 0
		}
		r.ResistanceOhm = round2(ohm)
		r.Continuity = ohm <= cal.ContOhm || dMv <= cal.DiodeShortMv
	}

	// 4. Current & Power (INA226 / INA219 auto-detected OR low-side shunt resistor)
	var curMa float64
	if raw.INA > 0 {
		curMa = raw.INAMa + cal.CurrOffsetMa
		deadband := 0.5
		if raw.INA == 2 {
			deadband = 0.1 // INA226 16-bit detects 0.1mA leakage
		}
		if math.Abs(curMa) < deadband {
			curMa = 0
		}
		r.CurrentMa = round2(curMa)
		vForPower := raw.INAV
		if vForPower <= 0.05 {
			vForPower = r.VoltageV
		}
		r.PowerW = round4((vForPower * math.Abs(curMa)) / 1000.0)
	} else {
		shunt := cal.RShuntOhm
		if shunt <= 0 {
			shunt = 1.0
		}
		curMa = (raw.IMv / shunt) + cal.CurrOffsetMa
		if curMa < 2.0 {
			curMa = 0
		}
		r.CurrentMa = round1(curMa)
		vForPower := r.VoltageV
		if vForPower <= 0.1 {
			vForPower = 4.0
		}
		r.PowerW = round4((vForPower * curMa) / 1000.0)
	}
	r.CurrentTag = classifyPhoneCurrent(r.CurrentMa)

	return r
}

func classifyPhoneVoltage(v float64) (tag string, level string, battPct int) {
	battPct = -1
	switch {
	case v < 0.05:
		return "0V / No Voltage", "idle", -1
	case v >= 1.10 && v <= 1.30:
		return "1.2V Core / RAM Rail", "ok", -1
	case v >= 1.70 && v <= 1.92:
		return "1.8V Logic / I2C Rail", "ok", -1
	case v >= 2.70 && v <= 2.95:
		return "2.8V Camera / Sensor Rail", "ok", -1
	case v >= 3.00 && v < 3.45:
		return "3.3V Rail / Low Li-Ion Battery", "warn", 5
	case v >= 3.45 && v <= 4.40:
		pct := int(math.Round(((v - 3.45) / (4.20 - 3.45)) * 100.0))
		if pct < 0 {
			pct = 0
		}
		if pct > 100 {
			pct = 100
		}
		if v >= 4.25 {
			return fmt.Sprintf("HV Li-Ion Battery (%.2fV — Full)", v), "ok", 100
		}
		if v < 3.65 {
			return fmt.Sprintf("Li-Ion Battery Low (%d%% — အားသွင်းရန်)", pct), "warn", pct
		}
		return fmt.Sprintf("Li-Ion Battery OK (%d%%)", pct), "ok", pct
	case v >= 4.75 && v <= 5.35:
		return "USB 5V VBUS (Normal Charge)", "ok", -1
	case v >= 8.50 && v <= 9.60:
		return "USB Fast Charge 9V (QC/PD)", "ok", -1
	case v >= 11.40 && v <= 12.60:
		return "USB PD / DC 12V", "ok", -1
	case v >= 14.50 && v <= 28.00:
		return "Backlight Boost / USB-PD 20V", "warn", -1
	case v > 28.00:
		return "HIGH DC VOLTAGE! (>28V သတိပြု)", "danger", -1
	default:
		return "DC Voltage", "ok", -1
	}
}

func classifyPhoneCurrent(ma float64) string {
	switch {
	case ma < 2:
		return "0 mA (Standby / No Load)"
	case ma < 35:
		return "Sleep / Minor Leakage (10-35mA)"
	case ma < 150:
		return "Boot Trigger / Pre-Boot (35-150mA)"
	case ma < 800:
		return "Normal Phone Boot / Active Load"
	case ma < 1800:
		return "Heavy Load / Fast Charging"
	default:
		return "HIGH CURRENT / POSSIBLE SHORT (>1.8A)"
	}
}

func round1(v float64) float64 { return math.Round(v*10) / 10 }
func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round3(v float64) float64 { return math.Round(v*1000) / 1000 }
func round4(v float64) float64 { return math.Round(v*10000) / 10000 }

// AutoTriggerTracker implements JTX A9 high-speed pin auto-trigger capture.
type AutoTriggerTracker struct {
	Enabled      bool
	armed        bool
	candidateV   float64
	stableCount  int
	lastLatchedV float64
	history      []AutoTriggerEntry
}

func NewAutoTriggerTracker() *AutoTriggerTracker {
	return &AutoTriggerTracker{
		Enabled: true,
		armed:   true,
	}
}

func (a *AutoTriggerTracker) Update(r *Reading) {
	if !a.Enabled {
		r.AutoHistory = a.snapshot()
		return
	}
	if r.DiodeOpen {
		a.armed = true
		a.stableCount = 0
		a.candidateV = 0
		r.AutoHistory = a.snapshot()
		return
	}

	// Allow rapid pin-to-pin sliding if value jumps cleanly by >85mV after already latching
	if !a.armed && math.Abs(r.DiodeV-a.lastLatchedV) > 0.085 {
		a.armed = true
		a.stableCount = 0
	}

	if a.armed {
		if a.stableCount == 0 {
			a.candidateV = r.DiodeV
			a.stableCount = 1
		} else if math.Abs(r.DiodeV-a.candidateV) <= 0.018 {
			a.candidateV = (a.candidateV*float64(a.stableCount) + r.DiodeV) / float64(a.stableCount+1)
			a.stableCount++
			if a.stableCount >= 3 {
				entry := AutoTriggerEntry{
					ValueV: round3(a.candidateV),
					Status: r.DiodeStatus,
					Ts:     r.TimestampMs,
				}
				a.history = append([]AutoTriggerEntry{entry}, a.history...)
				if len(a.history) > 8 {
					a.history = a.history[:8]
				}
				a.lastLatchedV = a.candidateV
				a.armed = false
				a.stableCount = 0
				r.AutoTriggered = true
			}
		} else {
			a.candidateV = r.DiodeV
			a.stableCount = 1
		}
	}
	r.AutoHistory = a.snapshot()
}

func (a *AutoTriggerTracker) Clear() {
	a.history = nil
	a.armed = true
	a.stableCount = 0
}

func (a *AutoTriggerTracker) snapshot() []AutoTriggerEntry {
	if len(a.history) == 0 {
		return []AutoTriggerEntry{}
	}
	out := make([]AutoTriggerEntry, len(a.history))
	copy(out, a.history)
	return out
}

// EnergyTracker accumulates mAh, mWh, and elapsed seconds (JTX A9 Charging Analyzer).
type EnergyTracker struct {
	Running   bool
	Mah       float64
	Mwh       float64
	TimerSec  float64
	lastTick  time.Time
}

func NewEnergyTracker() *EnergyTracker {
	return &EnergyTracker{Running: true}
}

func (e *EnergyTracker) Update(r *Reading, now time.Time) {
	if !e.Running {
		e.lastTick = time.Time{}
		r.Mah = round2(e.Mah)
		r.Mwh = round2(e.Mwh)
		r.TimerSec = round1(e.TimerSec)
		r.EnergyRunning = false
		return
	}
	if !e.lastTick.IsZero() {
		dt := now.Sub(e.lastTick).Seconds()
		if dt > 0 && dt < 2.0 {
			e.TimerSec += dt
			dtHours := dt / 3600.0
			e.Mah += math.Abs(r.CurrentMa) * dtHours
			e.Mwh += (r.PowerW * 1000.0) * dtHours
		}
	}
	e.lastTick = now
	r.Mah = round2(e.Mah)
	r.Mwh = round2(e.Mwh)
	r.TimerSec = round1(e.TimerSec)
	r.EnergyRunning = true
}

func (e *EnergyTracker) Reset() {
	e.Mah = 0
	e.Mwh = 0
	e.TimerSec = 0
	e.lastTick = time.Time{}
}

// MeterManager manages the active ESP32-S3 serial connection or demo simulator and SSE subscribers.
type MeterManager struct {
	store *Store

	mu          sync.Mutex
	port        io.ReadWriteCloser
	status      ConnectionStatus
	stopCh      chan struct{}
	lastRead    *Reading
	autoTrigger *AutoTriggerTracker
	energy      *EnergyTracker

	subMu sync.Mutex
	subs  map[chan Reading]struct{}
}

func NewMeterManager(store *Store) *MeterManager {
	return &MeterManager{
		store: store,
		status: ConnectionStatus{
			Baud:   115200,
			RateMs: 20,
		},
		autoTrigger: NewAutoTriggerTracker(),
		energy:      NewEnergyTracker(),
		subs:        make(map[chan Reading]struct{}),
	}
}

func (m *MeterManager) Subscribe() chan Reading {
	ch := make(chan Reading, 24)
	m.subMu.Lock()
	m.subs[ch] = struct{}{}
	m.subMu.Unlock()
	return ch
}

func (m *MeterManager) Unsubscribe(ch chan Reading) {
	m.subMu.Lock()
	delete(m.subs, ch)
	m.subMu.Unlock()
}

func (m *MeterManager) broadcast(r Reading) {
	m.mu.Lock()
	m.autoTrigger.Update(&r)
	m.energy.Update(&r, time.Now())
	cp := r
	m.lastRead = &cp
	m.mu.Unlock()

	m.subMu.Lock()
	for ch := range m.subs {
		select {
		case ch <- r:
		default:
		}
	}
	m.subMu.Unlock()
}

func (m *MeterManager) SetAutoTrigger(enabled bool) {
	m.mu.Lock()
	m.autoTrigger.Enabled = enabled
	m.mu.Unlock()
}

func (m *MeterManager) ClearAutoHistory() {
	m.mu.Lock()
	m.autoTrigger.Clear()
	m.mu.Unlock()
}

func (m *MeterManager) ResetEnergy() {
	m.mu.Lock()
	m.energy.Reset()
	m.mu.Unlock()
}

func (m *MeterManager) ToggleEnergy() bool {
	m.mu.Lock()
	m.energy.Running = !m.energy.Running
	running := m.energy.Running
	m.mu.Unlock()
	return running
}

func (m *MeterManager) SetRateMs(ms int) {
	if ms < 10 {
		ms = 10
	}
	if ms > 500 {
		ms = 500
	}
	m.mu.Lock()
	m.status.RateMs = ms
	m.mu.Unlock()
	_ = m.SendCommand(fmt.Sprintf("RATE:%d", ms))
}

func (m *MeterManager) Status() ConnectionStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.status
}

func (m *MeterManager) LastReading() *Reading {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastRead == nil {
		return nil
	}
	cp := *m.lastRead
	return &cp
}

func (m *MeterManager) Disconnect() {
	m.mu.Lock()
	if m.stopCh != nil {
		close(m.stopCh)
		m.stopCh = nil
	}
	if m.port != nil {
		_ = m.port.Close()
		m.port = nil
	}
	rate := m.status.RateMs
	if rate <= 0 {
		rate = 20
	}
	m.status = ConnectionStatus{Baud: 115200, RateMs: rate}
	m.mu.Unlock()
}

func (m *MeterManager) Connect(portName string, baud int) error {
	if baud <= 0 {
		baud = 115200
	}
	m.Disconnect()

	p, err := openSerialPort(portName, baud)
	if err != nil {
		m.mu.Lock()
		m.status.Error = err.Error()
		m.mu.Unlock()
		return err
	}

	stopCh := make(chan struct{})
	m.mu.Lock()
	rate := m.status.RateMs
	if rate <= 0 {
		rate = 20
	}
	m.port = p
	m.stopCh = stopCh
	m.status = ConnectionStatus{
		Connected: true,
		Demo:      false,
		Port:      portName,
		Baud:      baud,
		RateMs:    rate,
	}
	m.mu.Unlock()

	m.store.SaveLastPort(portName)

	go func() {
		time.Sleep(150 * time.Millisecond)
		cal := m.store.GetCalibration()
		_ = m.SendCommand("PING")
		_ = m.SendCommand(fmt.Sprintf("RATE:%d", rate))
		if cal.HwBuzzer {
			_ = m.SendCommand("BUZZ:1")
		} else {
			_ = m.SendCommand("BUZZ:0")
		}
		_ = m.SendCommand(fmt.Sprintf("SHORTMV:%.0f", cal.DiodeShortMv))
	}()

	go m.readSerialLoop(p, portName, stopCh)
	return nil
}

func (m *MeterManager) SendCommand(cmd string) error {
	m.mu.Lock()
	p := m.port
	m.mu.Unlock()
	if p == nil {
		return nil
	}
	_, err := p.Write([]byte(strings.TrimSpace(cmd) + "\n"))
	return err
}

func (m *MeterManager) readSerialLoop(p io.ReadWriteCloser, portName string, stopCh chan struct{}) {
	reader := bufio.NewReaderSize(p, 4096)
	var lineBuf strings.Builder
	buf := make([]byte, 256)

	for {
		select {
		case <-stopCh:
			return
		default:
		}

		n, err := reader.Read(buf)
		if n > 0 {
			for i := 0; i < n; i++ {
				ch := buf[i]
				if ch == '\n' {
					line := strings.TrimSpace(lineBuf.String())
					lineBuf.Reset()
					if strings.HasPrefix(line, "{") && strings.HasSuffix(line, "}") {
						m.processJSONLine(line, portName)
					}
				} else if ch != '\r' && lineBuf.Len() < 512 {
					lineBuf.WriteByte(ch)
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				time.Sleep(10 * time.Millisecond)
				continue
			}
			select {
			case <-stopCh:
				return
			default:
				m.mu.Lock()
				if m.port == p {
					_ = p.Close()
					m.port = nil
					m.status.Connected = false
					m.status.Error = fmt.Sprintf("Serial disconnected: %v", err)
				}
				m.mu.Unlock()
				return
			}
		}
	}
}

func (m *MeterManager) processJSONLine(line string, portName string) {
	var raw RawFrame
	if err := json.Unmarshal([]byte(line), &raw); err != nil {
		return
	}
	if raw.Pong == 1 || raw.Ready == 1 {
		m.mu.Lock()
		if raw.FW != "" {
			m.status.Firmware = raw.FW
		}
		if raw.Board != "" {
			m.status.Board = raw.Board
		}
		m.status.INAType = raw.INA
		m.status.HasINA219 = raw.INA > 0
		m.status.HasADS1115 = raw.ADS == 1
		if raw.Rate > 0 {
			m.status.RateMs = raw.Rate
		}
		m.mu.Unlock()
		if raw.Ms == 0 && raw.VMv == 0 && raw.DMv == 0 {
			return
		}
	}

	m.mu.Lock()
	m.status.INAType = raw.INA
	m.status.HasINA219 = raw.INA > 0
	m.status.HasADS1115 = raw.ADS == 1
	m.mu.Unlock()

	cal := m.store.GetCalibration()
	reading := ComputeReading(raw, cal, portName, false)
	m.broadcast(reading)
}

func (m *MeterManager) StartDemo() {
	m.Disconnect()

	stopCh := make(chan struct{})
	m.mu.Lock()
	m.stopCh = stopCh
	m.status = ConnectionStatus{
		Connected: true,
		Demo:      true,
		Port:      "DEMO-ESP32-S3",
		Baud:      115200,
		Firmware:  "2.0.0-sim",
		Board:     "ESP32-S3 (JTX A9 Simulator)",
		RateMs:    25,
	}
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(35 * time.Millisecond)
		defer ticker.Stop()
		step := 0
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				step++
				t := float64(step) * 0.035
				// Realistic phone repair cycle including brief OL gaps so Auto-Trigger fires cleanly!
				cycle := step % 360
				var raw RawFrame
				raw.Ms = uint64(step * 35)

				switch {
				case cycle < 65: // Good VBAT Diode (0.458V) + Battery 4.12V + Boot Current 340mA
					raw.VMv = (4.12/11.0*1000.0) + math.Sin(t*3)*1.1
					raw.DMv = 458.0 + math.Sin(t*2)*1.5
					raw.IMv = 340.0 + math.Sin(t*6)*40.0
				case cycle < 85: // Probe lifted (OL)
					raw.VMv = (4.12/11.0*1000.0) + math.Sin(t*2)*0.8
					raw.DMv = 3150.0
					raw.IMv = 120.0 + math.Sin(t*4)*10.0
				case cycle < 150: // Good I2C Line (0.580V) + USB 5.05V + Charging 960mA
					raw.VMv = (5.05/11.0*1000.0) + math.Sin(t*4)*0.9
					raw.DMv = 580.0 + math.Sin(t*2)*1.2
					raw.IMv = 960.0 + math.Sin(t*5)*45.0
				case cycle < 170: // Probe lifted (OL)
					raw.VMv = (5.05/11.0*1000.0)
					raw.DMv = 3150.0
					raw.IMv = 420.0
				case cycle < 230: // SHORT CIRCUIT (0.008V) + High Boot Short 1.95A
					raw.VMv = (3.85/11.0*1000.0) + math.Sin(t*2)*1.2
					raw.DMv = 8.0 + math.Abs(math.Sin(t*6))*2.5
					raw.IMv = 1950.0 + math.Sin(t*8)*55.0
				case cycle < 250: // Probe lifted (OL)
					raw.VMv = (9.02/11.0*1000.0)
					raw.DMv = 3150.0
					raw.IMv = 85.0
				case cycle < 315: // Leaky Cap (0.145V LOW) + QC 9V Fast Charge
					raw.VMv = (9.02/11.0*1000.0) + math.Sin(t*3)*1.4
					raw.DMv = 145.0 + math.Sin(t*3)*2.5
					raw.IMv = 1450.0 + math.Sin(t*4)*35.0
				default: // Open Line (OL) + Backlight 18.4V
					raw.VMv = (18.4/11.0*1000.0) + math.Sin(t*2)*1.8
					raw.DMv = 3160.0
					raw.IMv = 22.0 + math.Sin(t*2)*2.0
				}

				cal := m.store.GetCalibration()
				m.broadcast(ComputeReading(raw, cal, "DEMO-ESP32-S3", true))
			}
		}
	}()
}
