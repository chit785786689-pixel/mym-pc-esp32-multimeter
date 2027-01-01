package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
)

type Calibration struct {
	R1Ohm         float64 `json:"r1_ohm"`          // Voltage divider top resistor (default 100k)
	R2Ohm         float64 `json:"r2_ohm"`          // Voltage divider bottom resistor (default 10k)
	RRefOhm       float64 `json:"r_ref_ohm"`       // Diode / Ohm pull-up resistor (default 1k)
	V3v3          float64 `json:"v_3v3"`           // Actual 3.3V rail voltage on ESP32-S3
	RShuntOhm     float64 `json:"r_shunt_ohm"`     // Optional low-side current shunt (default 1.0 ohm)
	VoltOffsetV   float64 `json:"volt_offset_v"`   // Voltage zero/offset calibration
	DiodeOffsetMv float64 `json:"diode_offset_mv"` // Diode/probe lead drop offset (mV)
	CurrOffsetMa  float64 `json:"curr_offset_ma"`  // Current zero offset (mA)
	ContOhm       float64 `json:"cont_ohm"`        // Continuity beep threshold (ohms)
	DiodeShortMv  float64 `json:"diode_short_mv"`  // Diode SHORT threshold (mV)
	DiodeLowMv    float64 `json:"diode_low_mv"`    // Diode LOW/LEAKY threshold (mV)
	DiodeHighMv   float64 `json:"diode_high_mv"`   // Diode HIGH warning threshold (mV)
	DiodeOpenMv   float64 `json:"diode_open_mv"`   // Open Line (OL) threshold (mV)
	AudioBeep     bool    `json:"audio_beep"`      // PC Speaker continuity/short beep
	HwBuzzer      bool    `json:"hw_buzzer"`       // ESP32 GPIO7 hardware buzzer
}

type PinEntry struct {
	ID         string   `json:"id"`
	Name       string   `json:"name"`
	MinV       float64  `json:"min_v"`
	MaxV       float64  `json:"max_v"`
	MeasuredV  *float64 `json:"measured_v"`
	MeasuredOL bool     `json:"measured_ol"`
	Note       string   `json:"note"`
}

type BoardProfile struct {
	ID   string     `json:"id"`
	Name string     `json:"name"`
	Pins []PinEntry `json:"pins"`
}

type AppConfig struct {
	Calibration   Calibration    `json:"calibration"`
	LastPort      string         `json:"last_port"`
	BoardProfiles []BoardProfile `json:"board_profiles"`
}

func defaultCalibration() Calibration {
	return Calibration{
		R1Ohm:         100000,
		R2Ohm:         10000,
		RRefOhm:       1000,
		V3v3:          3.30,
		RShuntOhm:     1.0,
		VoltOffsetV:   0,
		DiodeOffsetMv: 0,
		CurrOffsetMa:  0,
		ContOhm:       50,
		DiodeShortMv:  60,
		DiodeLowMv:    220,
		DiodeHighMv:   950,
		DiodeOpenMv:   2850,
		AudioBeep:     true,
		HwBuzzer:      true,
	}
}

func defaultBoardProfiles() []BoardProfile {
	return []BoardProfile{
		{
			ID:   "smartphone-main",
			Name: "Smartphone Main Power Rails (ယေဘုယျ ဖုန်း Main လိုင်းများ)",
			Pins: []PinEntry{
				{ID: "vbat", Name: "VBAT / BATT_CON (+)", MinV: 0.30, MaxV: 0.65, Note: "Battery connector positive line"},
				{ID: "vph", Name: "VPH_PWR / VDD_MAIN", MinV: 0.28, MaxV: 0.55, Note: "Main system power rail (short ဖြစ်အများဆုံး)"},
				{ID: "vbus", Name: "USB_VBUS (5V Input)", MinV: 0.40, MaxV: 0.75, Note: "Charging input rail"},
				{ID: "v18", Name: "VIO_1P8 (1.8V Rail)", MinV: 0.25, MaxV: 0.55, Note: "Logic & I2C pull-up rail"},
				{ID: "v28", Name: "VDD_2P8 (2.8V Rail)", MinV: 0.30, MaxV: 0.65, Note: "Camera / Sensor rail"},
				{ID: "i2c_sda", Name: "I2C_SDA", MinV: 0.35, MaxV: 0.75, Note: "Data bus (OL ဖြစ်ရင် Pull-up/IC ပြုတ်)"},
				{ID: "i2c_scl", Name: "I2C_SCL", MinV: 0.35, MaxV: 0.75, Note: "Clock bus"},
				{ID: "pwr_key", Name: "PWR_KEY (Power Button)", MinV: 0.40, MaxV: 1.20, Note: "Power key line to PMIC"},
			},
		},
		{
			ID:   "usb-charging",
			Name: "USB-C / Charging Port Lines (အားသွင်းပေါက် စစ်ရန်)",
			Pins: []PinEntry{
				{ID: "c_vbus", Name: "VBUS (Pin A4/B9)", MinV: 0.40, MaxV: 0.75, Note: "5V/9V/20V charging input"},
				{ID: "c_dp", Name: "USB_D+ (DP)", MinV: 0.45, MaxV: 0.85, Note: "Data+ (D- နဲ့ တန်ဖိုးနီးစပ်ရမယ်)"},
				{ID: "c_dm", Name: "USB_D- (DM)", MinV: 0.45, MaxV: 0.85, Note: "Data- (D+ နဲ့ 0.05V ထက်ပိုကွာရင် IC/Line ချို့ယွင်း)"},
				{ID: "c_cc1", Name: "USB_CC1", MinV: 0.45, MaxV: 0.85, Note: "Type-C orientation & PD detect"},
				{ID: "c_cc2", Name: "USB_CC2", MinV: 0.45, MaxV: 0.85, Note: "Type-C orientation & PD detect"},
				{ID: "c_sbu1", Name: "SBU1 / ID", MinV: 0.40, MaxV: 0.90, Note: "Sideband / OTG line"},
			},
		},
		{
			ID:   "display-backlight",
			Name: "LCD / OLED / Backlight Connector (မျက်နှာပြင် လိုင်းများ)",
			Pins: []PinEntry{
				{ID: "bl_a", Name: "BL_ANODE (LED+)", MinV: 0.40, MaxV: 0.75, Note: "Backlight boost anode (OL ဆို Coil/Diode ပြတ်)"},
				{ID: "bl_k1", Name: "BL_CATHODE 1 (LED-)", MinV: 0.45, MaxV: 0.85, Note: "Backlight cathode return"},
				{ID: "lcm_vsp", Name: "LCM_AVDD (+5.5V)", MinV: 0.45, MaxV: 0.80, Note: "LCD positive bias"},
				{ID: "lcm_vsn", Name: "LCM_AVEE (-5.5V)", MinV: 0.45, MaxV: 0.80, Note: "LCD negative bias"},
				{ID: "mipi_0", Name: "MIPI_DSI Data/Clk", MinV: 0.30, MaxV: 0.65, Note: "MIPI pair တွေ အချင်းချင်း တန်ဖိုးတူရမယ်"},
				{ID: "tp_rst", Name: "TOUCH_RST / INT", MinV: 0.35, MaxV: 0.75, Note: "Touch control line"},
			},
		},
	}
}

type Store struct {
	mu   sync.RWMutex
	path string
	cfg  AppConfig
}

func resolveConfigPath(customPath string) string {
	if customPath != "" {
		return customPath
	}
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		// Check if executable directory is writable (portable mode)
		testPath := filepath.Join(dir, ".mym_write_test")
		if f, err := os.Create(testPath); err == nil {
			_ = f.Close()
			_ = os.Remove(testPath)
			return filepath.Join(dir, "multimeter_config.json")
		}
	}
	if cfgDir, err := os.UserConfigDir(); err == nil {
		appDir := filepath.Join(cfgDir, "MYM-PC-ESP32-Multimeter")
		_ = os.MkdirAll(appDir, 0o755)
		return filepath.Join(appDir, "multimeter_config.json")
	}
	return "multimeter_config.json"
}

func NewStore(customPath string) *Store {
	s := &Store{
		path: resolveConfigPath(customPath),
		cfg: AppConfig{
			Calibration:   defaultCalibration(),
			BoardProfiles: defaultBoardProfiles(),
		},
	}
	s.load()
	return s
}

func (s *Store) load() {
	raw, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var loaded AppConfig
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	// Backfill zero/missing calibration values safely
	def := defaultCalibration()
	if loaded.Calibration.R1Ohm <= 0 {
		loaded.Calibration.R1Ohm = def.R1Ohm
	}
	if loaded.Calibration.R2Ohm <= 0 {
		loaded.Calibration.R2Ohm = def.R2Ohm
	}
	if loaded.Calibration.RRefOhm <= 0 {
		loaded.Calibration.RRefOhm = def.RRefOhm
	}
	if loaded.Calibration.V3v3 <= 0 {
		loaded.Calibration.V3v3 = def.V3v3
	}
	if loaded.Calibration.RShuntOhm <= 0 {
		loaded.Calibration.RShuntOhm = def.RShuntOhm
	}
	if loaded.Calibration.ContOhm <= 0 {
		loaded.Calibration.ContOhm = def.ContOhm
	}
	if loaded.Calibration.DiodeShortMv <= 0 {
		loaded.Calibration.DiodeShortMv = def.DiodeShortMv
	}
	if loaded.Calibration.DiodeLowMv <= 0 {
		loaded.Calibration.DiodeLowMv = def.DiodeLowMv
	}
	if loaded.Calibration.DiodeHighMv <= 0 {
		loaded.Calibration.DiodeHighMv = def.DiodeHighMv
	}
	if loaded.Calibration.DiodeOpenMv <= 0 {
		loaded.Calibration.DiodeOpenMv = def.DiodeOpenMv
	}
	if len(loaded.BoardProfiles) == 0 {
		loaded.BoardProfiles = defaultBoardProfiles()
	}
	s.cfg = loaded
}

func (s *Store) saveLocked() error {
	data, err := json.MarshalIndent(s.cfg, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}

func (s *Store) Get() AppConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	// Deep-copy slice via JSON round-trip to prevent races
	b, _ := json.Marshal(s.cfg)
	var out AppConfig
	_ = json.Unmarshal(b, &out)
	return out
}

func (s *Store) GetCalibration() Calibration {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cfg.Calibration
}

func (s *Store) SaveCalibration(cal Calibration) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.Calibration = cal
	return s.saveLocked()
}

func (s *Store) SaveLastPort(port string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.LastPort = port
	_ = s.saveLocked()
}

func (s *Store) SaveBoardProfiles(profiles []BoardProfile) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cfg.BoardProfiles = profiles
	return s.saveLocked()
}
