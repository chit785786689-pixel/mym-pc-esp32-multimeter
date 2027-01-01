package main

import (
	"math"
	"path/filepath"
	"testing"
)

func TestComputeReadingVoltageAndBattery(t *testing.T) {
	cal := defaultCalibration()
	// 4.10V input through 100k/10k divider (ratio 11) => 372.727mV
	r := ComputeReading(RawFrame{VMv: 372.73, DMv: 3100}, cal, "COM3", false)
	if math.Abs(r.VoltageV-4.10) > 0.02 {
		t.Fatalf("expected ~4.10V, got %.3fV", r.VoltageV)
	}
	if r.BatteryPct < 80 || r.BatteryPct > 95 {
		t.Fatalf("expected battery pct ~87%%, got %d%%", r.BatteryPct)
	}
	if !r.DiodeOpen || r.DiodeStatus != "OL" {
		t.Fatalf("expected OL diode status, got %s", r.DiodeStatus)
	}
}

func TestComputeReadingDiodeModesAndContinuity(t *testing.T) {
	cal := defaultCalibration()

	// Dead short
	shortR := ComputeReading(RawFrame{DMv: 12.0}, cal, "COM3", false)
	if shortR.DiodeStatus != "SHORT" || !shortR.Continuity {
		t.Fatalf("expected SHORT & Continuity=true, got status=%s cont=%v", shortR.DiodeStatus, shortR.Continuity)
	}

	// Normal silicon diode drop (450mV)
	goodR := ComputeReading(RawFrame{DMv: 450.0}, cal, "COM3", false)
	if goodR.DiodeStatus != "GOOD" || goodR.Continuity {
		t.Fatalf("expected GOOD & Continuity=false, got status=%s cont=%v", goodR.DiodeStatus, goodR.Continuity)
	}

	// 1kΩ resistor with 1kΩ R_ref at 3.3V => 1650mV
	ohmR := ComputeReading(RawFrame{DMv: 1650.0}, cal, "COM3", false)
	if math.Abs(ohmR.ResistanceOhm-1000.0) > 5.0 {
		t.Fatalf("expected ~1000 ohm, got %.2f ohm", ohmR.ResistanceOhm)
	}
}

func TestComputeReadingCurrentINA219AndShunt(t *testing.T) {
	cal := defaultCalibration()

	// Shunt fallback (1 ohm): 450mV => 450mA
	shuntR := ComputeReading(RawFrame{VMv: 363.6, IMv: 450.0}, cal, "COM3", false)
	if math.Abs(shuntR.CurrentMa-450.0) > 1.0 {
		t.Fatalf("expected 450mA from shunt, got %.1fmA", shuntR.CurrentMa)
	}

	// INA219 auto-detected
	inaR := ComputeReading(RawFrame{INA: 1, INAV: 5.02, INAMa: 1200.0}, cal, "COM3", false)
	if !inaR.HasINA219 || math.Abs(inaR.CurrentMa-1200.0) > 0.5 {
		t.Fatalf("expected INA219 1200mA, got has=%v ma=%.1f", inaR.HasINA219, inaR.CurrentMa)
	}
	if math.Abs(inaR.PowerW-6.024) > 0.05 {
		t.Fatalf("expected ~6.024W, got %.3fW", inaR.PowerW)
	}
}

func TestStorePersistence(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "cfg.json")
	s := NewStore(tmp)

	cal := s.GetCalibration()
	cal.R1Ohm = 99500
	cal.V3v3 = 3.28
	if err := s.SaveCalibration(cal); err != nil {
		t.Fatalf("SaveCalibration failed: %v", err)
	}

	s2 := NewStore(tmp)
	if s2.GetCalibration().R1Ohm != 99500 || s2.GetCalibration().V3v3 != 3.28 {
		t.Fatalf("reloaded calibration mismatch: %+v", s2.GetCalibration())
	}
	if len(s2.Get().BoardProfiles) < 3 {
		t.Fatalf("expected default phone repair board profiles")
	}
}
