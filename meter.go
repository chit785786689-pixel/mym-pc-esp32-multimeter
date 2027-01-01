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

// RawFrame matches the JSON line streamed by firmware/esp32s3_multimeter.ino
type RawFrame struct {
	VMv   float64 `json:"v_mv"`
	DMv   float64 `json:"d_mv"`
	IMv   float64 `json:"i_mv"`
	INA   int     `json:"ina"`
	INAV  float64 `json:"ina_v"`
	INAMa float64 `json:"ina_ma"`
	Btn   int     `json:"btn"`
	Ms    uint64  `json:"ms"`
	Ready int     `json:"ready"`
	Pong  int     `json:"pong"`
	FW    string  `json:"fw"`
	Board string  `json:"board"`
}

// Reading is the calibrated, phone-repair-enriched measurement pushed to the UI
type Reading struct {
	TimestampMs   int64   `json:"ts"`
	Connected     bool    `json:"connected"`
	Demo          bool    `json:"demo"`
	Port          string  `json:"port"`
	HasINA219     bool    `json:"has_ina219"`
	RawVMv        float64 `json:"raw_v_mv"`
	RawDMv        float64 `json:"raw_d_mv"`
	RawIMv        float64 `json:"raw_i_mv"`

	VoltageV      float64 `json:"voltage_v"`
	VoltTag       string  `json:"volt_tag"`
	VoltLevel     string  `json:"volt_level"` // ok, warn, danger, idle
	BatteryPct    int     `json:"battery_pct"` // -1 if not in Li-Ion range

	DiodeV        float64 `json:"diode_v"`
	DiodeMv       float64 `json:"diode_mv"`
	DiodeOpen     bool    `json:"diode_open"`
	DiodeStatus   string  `json:"diode_status"` // SHORT, LOW, GOOD, HIGH, OL
	DiodeTag      string  `json:"diode_tag"`

	ResistanceOhm float64 `json:"resistance_ohm"` // -1 when OL
	ResistanceOL  bool    `json:"resistance_ol"`
	Continuity    bool    `json:"continuity"`

	CurrentMa     float64 `json:"current_ma"`
	PowerW        float64 `json:"power_w"`
	CurrentTag    string  `json:"current_tag"`

	CaptureBtn    bool    `json:"capture_btn"`
}

type ConnectionStatus struct {
	Connected bool   `json:"connected"`
	Demo      bool   `json:"demo"`
	Port      string `json:"port"`
	Baud      int    `json:"baud"`
	Firmware  string `json:"firmware"`
	Board     string `json:"board"`
	HasINA219 bool   `json:"has_ina219"`
	Error     string `json:"error"`
}

func ComputeReading(raw RawFrame, cal Calibration, port string, demo bool) Reading {
	r := Reading{
		TimestampMs: time.Now().UnixMilli(),
		Connected:   true,
		Demo:        demo,
		Port:        port,
		HasINA219:   raw.INA == 1,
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
	if raw.INA == 1 && raw.INAV > 0.1 && vVal < 0.08 {
		// If voltage divider isn't connected but INA219 bus voltage is active, show INA219 bus V
		vVal = raw.INAV
	}
	if vVal < 0.02 {
		vVal = 0
	}
	r.VoltageV = round3(vVal)
	r.VoltTag, r.VoltLevel, r.BatteryPct = classifyPhoneVoltage(r.VoltageV)

	// 2. Diode Mode calculation (GPIO5 with R_ref pull-up to 3.3V)
	dMv := raw.DMv + cal.DiodeOffsetMv
	if dMv < 0 {
		dMv = 0
	}
	r.DiodeMv = round1(dMv)
	r.DiodeV = round3(dMv / 1000.0)

	switch {
	case dMv >= cal.DiodeOpenMv:
		r.DiodeOpen = true
		r.DiodeStatus = "OL"
		r.DiodeTag = "Open Line (အဆက်ပြတ် / မထောက်ထား)"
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
	vSup := cal.V3v3
	if vSup <= 0.5 {
		vSup = 3.30
	}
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

	// 4. Current & Power (INA219 auto-detected OR low-side shunt resistor)
	var curMa float64
	if raw.INA == 1 {
		curMa = raw.INAMa + cal.CurrOffsetMa
		if math.Abs(curMa) < 0.5 {
			curMa = 0
		}
		r.CurrentMa = round1(curMa)
		vForPower := raw.INAV
		if vForPower <= 0.05 {
			vForPower = r.VoltageV
		}
		r.PowerW = round3((vForPower * math.Abs(curMa)) / 1000.0)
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
			vForPower = 4.0 // Reference nominal phone VBAT if V-probe isn't hooked simultaneously
		}
		r.PowerW = round3((vForPower * curMa) / 1000.0)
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

// MeterManager manages the active ESP32-S3 serial connection or demo simulator and SSE subscribers.
type MeterManager struct {
	store *Store

	mu       sync.Mutex
	port     io.ReadWriteCloser
	status   ConnectionStatus
	stopCh   chan struct{}
	lastRead *Reading

	subMu sync.Mutex
	subs  map[chan Reading]struct{}
}

func NewMeterManager(store *Store) *MeterManager {
	return &MeterManager{
		store: store,
		status: ConnectionStatus{
			Baud: 115200,
		},
		subs: make(map[chan Reading]struct{}),
	}
}

func (m *MeterManager) Subscribe() chan Reading {
	ch := make(chan Reading, 16)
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
	cp := r
	m.lastRead = &cp
	m.mu.Unlock()

	m.subMu.Lock()
	for ch := range m.subs {
		select {
		case ch <- r:
		default:
			// Drop stale frame if slow client
		}
	}
	m.subMu.Unlock()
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
	m.status = ConnectionStatus{Baud: 115200}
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
	m.port = p
	m.stopCh = stopCh
	m.status = ConnectionStatus{
		Connected: true,
		Demo:      false,
		Port:      portName,
		Baud:      baud,
	}
	m.mu.Unlock()

	m.store.SaveLastPort(portName)

	// Send initial PING and sync buzzer config
	go func() {
		time.Sleep(150 * time.Millisecond)
		cal := m.store.GetCalibration()
		_ = m.SendCommand("PING")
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
	reader := bufio.NewReaderSize(p, 2048)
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
				time.Sleep(15 * time.Millisecond)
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
		m.status.HasINA219 = raw.INA == 1
		m.mu.Unlock()
		if raw.Ms == 0 && raw.VMv == 0 && raw.DMv == 0 {
			return
		}
	}

	m.mu.Lock()
	m.status.HasINA219 = raw.INA == 1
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
		Firmware:  "1.0.0-sim",
		Board:     "ESP32-S3 (Simulator)",
	}
	m.mu.Unlock()

	go func() {
		ticker := time.NewTicker(60 * time.Millisecond)
		defer ticker.Stop()
		step := 0
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				step++
				t := float64(step) * 0.06
				// Cycle through realistic phone repair scenarios every 4 seconds
				phase := (step / 65) % 5
				var raw RawFrame
				raw.Ms = uint64(step * 60)

				switch phase {
				case 0: // Good Li-Ion Battery (4.12V) + Normal VBAT Diode (0.435V) + Boot Current 320mA
					raw.VMv = (4.12 / 11.0 * 1000.0) + math.Sin(t*3)*1.2
					raw.DMv = 435.0 + math.Sin(t*2)*2.0
					raw.IMv = 320.0 + math.Sin(t*5)*35.0
				case 1: // USB 5V VBUS (5.06V) + Good I2C Diode (0.518V) + Charging 980mA
					raw.VMv = (5.06 / 11.0 * 1000.0) + math.Sin(t*4)*1.0
					raw.DMv = 518.0 + math.Sin(t*2)*1.5
					raw.IMv = 980.0 + math.Sin(t*4)*45.0
				case 2: // SHORT CIRCUIT on VPH_PWR (0.008V) + High Current Spike
					raw.VMv = (3.85 / 11.0 * 1000.0) + math.Sin(t*2)*1.5
					raw.DMv = 8.0 + math.Abs(math.Sin(t*6))*3.0
					raw.IMv = 1920.0 + math.Sin(t*8)*60.0
				case 3: // Leaky Capacitor (0.145V LOW) + Fast Charge 9V
					raw.VMv = (9.02 / 11.0 * 1000.0) + math.Sin(t*3)*1.5
					raw.DMv = 145.0 + math.Sin(t*3)*4.0
					raw.IMv = 140.0 + math.Sin(t*4)*15.0
				case 4: // Open Line (OL) + Backlight 18.4V
					raw.VMv = (18.4 / 11.0 * 1000.0) + math.Sin(t*2)*2.0
					raw.DMv = 3120.0
					raw.IMv = 18.0 + math.Sin(t*2)*3.0
				}

				cal := m.store.GetCalibration()
				m.broadcast(ComputeReading(raw, cal, "DEMO-ESP32-S3", true))
			}
		}
	}()
}
