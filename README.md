# MYM-PC ESP32-S3 Multimeter (Phone Repair Edition)

A portable Windows 64-bit Desktop Multimeter (`.exe`) paired with zero-dependency **ESP32-S3** firmware tailored for **mobile phone repair benches**.

## Features
- **Diode Mode / Reverse-Bias GR Check (`GPIO5`)**: Instant `SHORT`, `LOW / LEAKY`, `GOOD`, `HIGH`, and `OL` classification for phone motherboards (VBAT, VPH_PWR, I2C, USB-C, Backlight).
- **Zero-Latency PC Speaker Continuity Beep**: Hear shorts immediately while working under a microscope (plus optional GPIO7 hardware buzzer).
- **DC Voltage (`GPIO4`, 0V–33V)**: Auto-recognizes Li-Ion Phone Batteries (with `%` gauge), USB 5V, QC/PD 9V/12V/20V, 1.8V/2.8V/3.3V rails, and Backlight boost rails.
- **Resistance & Continuity (`GPIO5`)**: 0Ω – 15kΩ resistance + configurable continuity threshold.
- **Current / Boot Curve (`GPIO6` Shunt or Auto-Detected `INA219` on `GPIO8/9`)**: Real-time 20 Hz Canvas waveform graph for phone boot current analysis.
- **Golden Board Pin Check**: Preloaded smartphone rail checklists (`Main Rails`, `USB-C Charging`, `LCD/Backlight`) with hands-free pin capture via `C` key or ESP32-S3 `BOOT` button (`GPIO0`) + CSV export.
- **Built-in Demo Simulator & Live Calibration**: Test the PC app before wiring, and calibrate resistors live without re-flashing.

## Hardware Wiring (ESP32-S3 — Minimum 3–4 Resistors)
- `GPIO4` ← `100kΩ` to Red Voltage Probe (`V+`), `10kΩ` to `GND` (+ optional 3.3V Zener).
- `3.3V` → `1kΩ` (`R_ref`) → Diode/Ohm Probe → `1kΩ` (`R_prot`) → `GPIO5`.
- `GND` → Black Common Probe (`COM`).
- Optional: `GPIO6` → `1Ω (2W)` low-side shunt to `GND`, OR plug an `INA219` into `GPIO8 (SDA)` / `GPIO9 (SCL)`.

> **SAFETY**: DC Low Voltage only (max 33V DC). NEVER connect to AC mains (220V). Always disconnect phone battery & charger before Diode/Ohm testing.

## Build
```bash
./build.sh
```
