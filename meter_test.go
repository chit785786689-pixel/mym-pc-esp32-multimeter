package main

import (
	"math"
	"path/filepath"
	"testing"
	"time"
)

func TestComputeReadingVoltageAndBattery(t *testing.T) {
	cal := defaultCalibration()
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

	shortR := ComputeReading(RawFrame{DMv: 12.0}, cal, "COM3", false)
	if shortR.DiodeStatus != "SHORT" || !shortR.Continuity {
		t.Fatalf("expected SHORT & Continuity=true, got status=%s cont=%v", shortR.DiodeStatus, shortR.Continuity)
	}

	goodR := ComputeReading(RawFrame{DMv: 450.0}, cal, "COM3", false)
	if goodR.DiodeStatus != "GOOD" || goodR.Continuity {
		t.Fatalf("expected GOOD & Continuity=false, got status=%s cont=%v", goodR.DiodeStatus, goodR.Continuity)
	}

	ohmR := ComputeReading(RawFrame{DMv: 1650.0}, cal, "COM3", false)
	if math.Abs(ohmR.ResistanceOhm-1000.0) > 5.0 {
		t.Fatalf("expected ~1000 ohm, got %.2f ohm", ohmR.ResistanceOhm)
	}
}

func TestComputeReadingINA226AndADS1115(t *testing.T) {
	cal := defaultCalibration()

	// INA226 (ina=2) with tiny 0.4mA phone standby leakage
	ina226R := ComputeReading(RawFrame{INA: 2, ADS: 1, INAV: 4.025, INAMa: 0.42}, cal, "COM3", false)
	if ina226R.INAType != 2 || !ina226R.HasADS1115 {
		t.Fatalf("expected INA226 and ADS1115 flags true")
	}
	if math.Abs(ina226R.CurrentMa-0.42) > 0.05 {
		t.Fatalf("expected 0.42mA leakage preserved by INA226, got %.2fmA", ina226R.CurrentMa)
	}
}

func TestAutoTriggerStateMachine(t *testing.T) {
	tracker := NewAutoTriggerTracker()
	cal := defaultCalibration()

	// 1. Open line arms trigger
	rOpen := ComputeReading(RawFrame{DMv: 3100}, cal, "COM3", false)
	tracker.Update(&rOpen)
	if rOpen.AutoTriggered || len(rOpen.AutoHistory) != 0 {
		t.Fatalf("should not trigger on OL")
	}

	// 2. Stable diode touch across 3 samples triggers once
	var triggered int
	for i := 0; i < 5; i++ {
		r := ComputeReading(RawFrame{DMv: 458.0}, cal, "COM3", false)
		tracker.Update(&r)
		if r.AutoTriggered {
			triggered++
		}
	}
	if triggered != 1 {
		t.Fatalf("expected exactly 1 auto-trigger on steady pin touch, got %d", triggered)
	}

	// 3. Rapid pin slide to 0.008V short triggers a second capture automatically
	var shortTriggered int
	for i := 0; i < 4; i++ {
		r := ComputeReading(RawFrame{DMv: 8.0}, cal, "COM3", false)
		tracker.Update(&r)
		if r.AutoTriggered {
			shortTriggered++
		}
	}
	if shortTriggered != 1 {
		t.Fatalf("expected 1 trigger after sliding to short pin, got %d", shortTriggered)
	}
	if len(tracker.history) != 2 || tracker.history[0].Status != "SHORT" {
		t.Fatalf("expected 2 entries with SHORT newest, got %+v", tracker.history)
	}
}

func TestEnergyIntegrator(t *testing.T) {
	et := NewEnergyTracker()
	t0 := time.Now()
	r1 := Reading{CurrentMa: 1000, PowerW: 5.0}
	et.Update(&r1, t0)
	r2 := Reading{CurrentMa: 1000, PowerW: 5.0}
	et.Update(&r2, t0.Add(1*time.Second))
	// 1000 mA for 1s = 1000/3600 = 0.2778 mAh => rounds to 0.28
	if math.Abs(r2.Mah-0.28) > 0.02 {
		t.Fatalf("expected ~0.28 mAh after 1s at 1A, got %.2f", r2.Mah)
	}
	if math.Abs(r2.Mwh-1.39) > 0.05 {
		t.Fatalf("expected ~1.39 mWh after 1s at 5W, got %.2f", r2.Mwh)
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
}
