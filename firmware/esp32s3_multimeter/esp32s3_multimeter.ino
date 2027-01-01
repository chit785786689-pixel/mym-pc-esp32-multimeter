/*
 * MYM-PC ESP32-S3 Phone Repair Multimeter Firmware v2.0.0 (JTX A9 Pro Edition)
 * Target: ESP32-S3 (Arduino-ESP32 Core, ZERO External Libraries!)
 *
 * Arduino IDE Settings:
 *   Board            : ESP32S3 Dev Module
 *   USB CDC On Boot  : Enabled  (Important for USB-C COM port!)
 *   Upload Speed     : 921600
 *   Baud Rate        : 115200
 *
 * Hardware Pinout (ESP32-S3 ADC1 - Factory eFuse Calibrated):
 *   GPIO4  (ADC1_CH3) : DC Voltage Probe (0-33V via 100kΩ / 10kΩ divider + optional 3.3V Zener)
 *   GPIO5  (ADC1_CH4) : Diode / Continuity / Ohm Probe (3.3V -> 1kΩ or 2.2kΩ -> Probe -> 1kΩ -> GPIO5)
 *   GPIO6  (ADC1_CH5) : Optional Low-Side Shunt Current Probe (0.5Ω or 1Ω shunt to GND)
 *   GPIO7             : Optional Active Buzzer (+) (Other leg to GND)
 *   GPIO0             : Built-in BOOT button -> Press to Capture Pin in PC App
 *   GPIO8 / GPIO9     : Optional I2C (SDA / SCL) — Auto-detects:
 *                         * INA226 (0x40, 16-bit 0.1mA precision Voltage + Current)
 *                         * INA219 (0x40, 12-bit Voltage + Current)
 *                         * ADS1115 (0x48, 16-bit ADC: A0=Voltage, A1=Diode/Ohm)
 *
 * Features in v2.0.0:
 *   - Up to 100 Hz (0.01s / 10ms) High-Speed Diode & Waveform Scan (RATE:10 / RATE:20 / RATE:50)
 *   - Trimmed-mean noise filter for rock-steady readings
 *   - Automatic INA226 / INA219 / ADS1115 detection with zero extra libraries
 *
 * SAFETY: DC LOW VOLTAGE ONLY (MAX 33V DC). NEVER CONNECT TO AC MAINS!
 */

#include <Arduino.h>
#include <Wire.h>

// ---- Pin Definitions (ESP32-S3) ----
static const int PIN_VOLT_ADC   = 4;   // ADC1_CH3: Voltage Divider Input
static const int PIN_DIODE_ADC  = 5;   // ADC1_CH4: Diode / Continuity / Resistance Input
static const int PIN_CURR_ADC   = 6;   // ADC1_CH5: Shunt Resistor Current Input
static const int PIN_BUZZER     = 7;   // Optional Active Buzzer
static const int PIN_CAPTURE    = 0;   // Built-in BOOT button (active LOW)
static const int PIN_I2C_SDA    = 8;   // Optional I2C SDA
static const int PIN_I2C_SCL    = 9;   // Optional I2C SCL

static const uint8_t INA_ADDR     = 0x40;
static const uint8_t ADS1115_ADDR = 0x48;

// Sensor types: 0 = none, 1 = INA219, 2 = INA226
static int  inaType    = 0;
static bool hasADS1115 = false;

// ---- Runtime Configuration ----
static unsigned long reportIntervalMs = 20;   // 50 Hz default (10ms = 100Hz High-Speed JTX mode)
static unsigned long lastReportMs     = 0;
static bool  hwBuzzerEnabled          = true;
static float hwShortThresholdMv       = 60.0f;

// Button debounce state
static bool lastBtnReading            = HIGH;
static bool btnStableState            = HIGH;
static unsigned long lastBtnChangeMs  = 0;
static bool pendingBtnEvent           = false;

static String cmdBuf;

// ---- Raw I2C 16-bit Big-Endian Helpers ----
static bool i2cWrite16(uint8_t addr, uint8_t reg, uint16_t val) {
  Wire.beginTransmission(addr);
  Wire.write(reg);
  Wire.write((uint8_t)(val >> 8));
  Wire.write((uint8_t)(val & 0xFF));
  return Wire.endTransmission() == 0;
}

static bool i2cRead16(uint8_t addr, uint8_t reg, uint16_t &out) {
  Wire.beginTransmission(addr);
  Wire.write(reg);
  if (Wire.endTransmission(false) != 0) return false;
  if (Wire.requestFrom((int)addr, 2) != 2) return false;
  uint8_t hi = Wire.read();
  uint8_t lo = Wire.read();
  out = ((uint16_t)hi << 8) | lo;
  return true;
}

static void initOptionalI2CSensors() {
  Wire.begin(PIN_I2C_SDA, PIN_I2C_SCL);
  Wire.setClock(400000);

  // 1. Probe INA226 / INA219 at 0x40
  Wire.beginTransmission(INA_ADDR);
  if (Wire.endTransmission() == 0) {
    uint16_t mfgId = 0;
    // INA226 has Manufacturer ID register 0xFE == 0x5449 ("TI")
    if (i2cRead16(INA_ADDR, 0xFE, mfgId) && mfgId == 0x5449) {
      // INA226: 4-sample avg, 1.1ms bus & shunt conversion, continuous mode (0x4327)
      if (i2cWrite16(INA_ADDR, 0x00, 0x4327)) {
        inaType = 2; // INA226
      }
    } else {
      // INA219: 32V bus, +/-320mV shunt, 12-bit continuous (0x399F)
      if (i2cWrite16(INA_ADDR, 0x00, 0x399F)) {
        inaType = 1; // INA219
      }
    }
  }

  // 2. Probe ADS1115 at 0x48
  Wire.beginTransmission(ADS1115_ADDR);
  if (Wire.endTransmission() == 0) {
    hasADS1115 = true;
  }
}

static bool readINASensor(float &busVolts, float &currentMa) {
  if (inaType == 2) {
    // INA226: Reg 0x02 Bus Voltage (1.25 mV/LSB), Reg 0x01 Shunt Voltage (2.5 uV/LSB)
    // Standard INA226 module has 0.1 ohm shunt -> I(mA) = (raw * 0.0025 mV) / 0.1 ohm = raw * 0.025 mA
    uint16_t rawBus = 0, rawShunt = 0;
    if (!i2cRead16(INA_ADDR, 0x02, rawBus) || !i2cRead16(INA_ADDR, 0x01, rawShunt)) return false;
    busVolts  = rawBus * 0.00125f;
    currentMa = ((int16_t)rawShunt) * 0.025f;
    return true;
  }
  if (inaType == 1) {
    // INA219: Reg 0x02 Bus Voltage ((raw>>3)*4mV), Reg 0x01 Shunt Voltage (10uV/LSB, 0.1 ohm => 0.1 mA/LSB)
    uint16_t rawBus = 0, rawShunt = 0;
    if (!i2cRead16(INA_ADDR, 0x02, rawBus) || !i2cRead16(INA_ADDR, 0x01, rawShunt)) return false;
    busVolts  = ((rawBus >> 3) * 4.0f) / 1000.0f;
    currentMa = ((int16_t)rawShunt) * 0.1f;
    return true;
  }
  return false;
}

// Single-shot fast 860 SPS read on ADS1115 channel (0..3), +/-4.096V PGA (0.125 mV/LSB)
static bool readADS1115Mv(uint8_t ch, float &outMv) {
  if (!hasADS1115 || ch > 3) return false;
  // OS=1 | MUX=(4+ch) | PGA=001 (+/-4.096V) | MODE=1 (single-shot) | DR=111 (860 SPS) | COMP_QUE=11
  uint16_t cfg = 0x8000 | ((uint16_t)(4 + ch) << 12) | 0x0200 | 0x0100 | 0x00E0 | 0x0003;
  if (!i2cWrite16(ADS1115_ADDR, 0x01, cfg)) return false;
  // Wait ~1.5ms for 860 SPS conversion
  unsigned long t0 = micros();
  uint16_t status = 0;
  while (micros() - t0 < 4000) {
    if (i2cRead16(ADS1115_ADDR, 0x01, status) && (status & 0x8000)) break;
    delayMicroseconds(200);
  }
  uint16_t raw = 0;
  if (!i2cRead16(ADS1115_ADDR, 0x00, raw)) return false;
  int16_t s = (int16_t)raw;
  if (s < 0) s = 0;
  outMv = s * 0.125f;
  return true;
}

// ---- Fast Trimmed-Mean Calibrated Millivolt Reader (ESP32-S3 ADC1) ----
static float readCalibratedMv(int pin, bool highSpeed) {
  const int n    = highSpeed ? 12 : 20;
  const int trim = highSpeed ? 2  : 4;
  uint32_t samples[20];

  for (int i = 0; i < n; i++) {
    samples[i] = analogReadMilliVolts(pin);
  }

  for (int i = 1; i < n; i++) {
    uint32_t key = samples[i];
    int j = i - 1;
    while (j >= 0 && samples[j] > key) {
      samples[j + 1] = samples[j];
      j--;
    }
    samples[j + 1] = key;
  }

  uint32_t sum = 0;
  for (int i = trim; i < n - trim; i++) {
    sum += samples[i];
  }
  return (float)sum / (float)(n - 2 * trim);
}

static void handleSerialCommand(String line) {
  line.trim();
  if (line.length() == 0) return;

  if (line == "PING") {
    Serial.printf("{\"pong\":1,\"fw\":\"2.0.0\",\"board\":\"ESP32-S3\",\"ina\":%d,\"ads\":%d,\"rate\":%lu}\n",
                  inaType, hasADS1115 ? 1 : 0, reportIntervalMs);
  } else if (line == "BUZZ:0") {
    hwBuzzerEnabled = false;
    digitalWrite(PIN_BUZZER, LOW);
  } else if (line == "BUZZ:1") {
    hwBuzzerEnabled = true;
  } else if (line.startsWith("SHORTMV:")) {
    float v = line.substring(8).toFloat();
    if (v >= 5.0f && v <= 500.0f) {
      hwShortThresholdMv = v;
    }
  } else if (line.startsWith("RATE:")) {
    int ms = line.substring(5).toInt();
    if (ms >= 10 && ms <= 500) {
      reportIntervalMs = (unsigned long)ms;
    }
  }
}

void setup() {
  Serial.begin(115200);
  delay(200);

  pinMode(PIN_BUZZER, OUTPUT);
  digitalWrite(PIN_BUZZER, LOW);
  pinMode(PIN_CAPTURE, INPUT_PULLUP);

  analogReadResolution(12);
  analogSetAttenuation(ADC_11db);
  analogSetPinAttenuation(PIN_VOLT_ADC, ADC_11db);
  analogSetPinAttenuation(PIN_DIODE_ADC, ADC_11db);
  analogSetPinAttenuation(PIN_CURR_ADC, ADC_11db);

  initOptionalI2CSensors();

  Serial.printf("{\"ready\":1,\"fw\":\"2.0.0\",\"board\":\"ESP32-S3\",\"ina\":%d,\"ads\":%d,\"rate\":%lu}\n",
                inaType, hasADS1115 ? 1 : 0, reportIntervalMs);
}

void loop() {
  // 1. Poll incoming commands from PC app
  while (Serial.available() > 0) {
    char c = (char)Serial.read();
    if (c == '\n' || c == '\r') {
      if (cmdBuf.length() > 0) {
        handleSerialCommand(cmdBuf);
        cmdBuf = "";
      }
    } else if (cmdBuf.length() < 64) {
      cmdBuf += c;
    }
  }

  // 2. Poll built-in BOOT button for hands-free Pin Capture
  bool reading = digitalRead(PIN_CAPTURE);
  if (reading != lastBtnReading) {
    lastBtnChangeMs = millis();
    lastBtnReading = reading;
  }
  if ((millis() - lastBtnChangeMs) > 35) {
    if (reading != btnStableState) {
      btnStableState = reading;
      if (btnStableState == LOW) {
        pendingBtnEvent = true;
      }
    }
  }

  // 3. Measure & stream JSON telemetry (up to 100 Hz / 0.01s)
  unsigned long now = millis();
  if (now - lastReportMs >= reportIntervalMs) {
    lastReportMs = now;
    bool fast = (reportIntervalMs <= 15);

    float vMv = 0.0f;
    float dMv = 0.0f;
    if (hasADS1115) {
      if (!readADS1115Mv(0, vMv)) vMv = readCalibratedMv(PIN_VOLT_ADC, fast);
      if (!readADS1115Mv(1, dMv)) dMv = readCalibratedMv(PIN_DIODE_ADC, fast);
    } else {
      vMv = readCalibratedMv(PIN_VOLT_ADC, fast);
      dMv = readCalibratedMv(PIN_DIODE_ADC, fast);
    }
    float iMv = readCalibratedMv(PIN_CURR_ADC, fast);

    float inaV  = 0.0f;
    float inaMa = 0.0f;
    int inaOk   = 0;
    if (inaType > 0 && readINASensor(inaV, inaMa)) {
      inaOk = inaType; // 1 = INA219, 2 = INA226
    }

    if (hwBuzzerEnabled && dMv <= hwShortThresholdMv) {
      digitalWrite(PIN_BUZZER, HIGH);
    } else {
      digitalWrite(PIN_BUZZER, LOW);
    }

    int btnVal = pendingBtnEvent ? 1 : 0;
    pendingBtnEvent = false;

    Serial.printf(
      "{\"v_mv\":%.2f,\"d_mv\":%.2f,\"i_mv\":%.2f,\"ina\":%d,\"ads\":%d,\"ina_v\":%.4f,\"ina_ma\":%.2f,\"btn\":%d,\"ms\":%lu}\n",
      vMv, dMv, iMv, inaOk, hasADS1115 ? 1 : 0, inaV, inaMa, btnVal, now
    );
  }
}
