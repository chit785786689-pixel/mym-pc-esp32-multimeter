/*
 * MYM-PC ESP32-S3 Phone Repair Multimeter Firmware v1.0.0
 * Target: ESP32-S3 (Arduino-ESP32 Core, Zero External Libraries!)
 *
 * Arduino IDE Settings:
 *   Board            : ESP32S3 Dev Module
 *   USB CDC On Boot  : Enabled  (Important for USB-C COM port!)
 *   Upload Speed     : 921600
 *   Baud Rate        : 115200
 *
 * Hardware Pinout (ESP32-S3 ADC1 - Calibrated eFuse):
 *   GPIO4  (ADC1_CH3) : DC Voltage Probe (0-33V via 100kΩ / 10kΩ divider + optional 3.3V Zener)
 *   GPIO5  (ADC1_CH4) : Diode / Continuity / Ohm Probe (3.3V -> 1kΩ -> Probe -> 1kΩ -> GPIO5)
 *   GPIO6  (ADC1_CH5) : Optional Low-Side Shunt Current Probe (0.5Ω or 1Ω shunt to GND)
 *   GPIO7             : Optional Active Buzzer (+) (Other leg to GND)
 *   GPIO0             : Built-in BOOT button -> Press to Capture Pin in PC App
 *   GPIO8 / GPIO9     : Optional I2C (SDA / SCL) -> Auto-detects INA219 at 0x40 if plugged in!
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
static const int PIN_I2C_SDA    = 8;   // Optional INA219 SDA
static const int PIN_I2C_SCL    = 9;   // Optional INA219 SCL

static const uint8_t INA219_ADDR = 0x40;

// ---- Runtime Configuration ----
static unsigned long reportIntervalMs = 50;   // 20 Hz default
static unsigned long lastReportMs     = 0;
static bool hwBuzzerEnabled           = true;
static float hwShortThresholdMv       = 55.0f;
static bool hasINA219                 = false;

// Button debounce state
static bool lastBtnReading            = HIGH;
static bool btnStableState            = HIGH;
static unsigned long lastBtnChangeMs  = 0;
static bool pendingBtnEvent           = false;

// Serial input buffer
static String cmdBuf;

// ---- Optional INA219 Raw I2C Helpers (No external library needed) ----
static bool ina219Write16(uint8_t reg, uint16_t val) {
  Wire.beginTransmission(INA219_ADDR);
  Wire.write(reg);
  Wire.write((uint8_t)(val >> 8));
  Wire.write((uint8_t)(val & 0xFF));
  return Wire.endTransmission() == 0;
}

static bool ina219Read16(uint8_t reg, uint16_t &out) {
  Wire.beginTransmission(INA219_ADDR);
  Wire.write(reg);
  if (Wire.endTransmission(false) != 0) return false;
  if (Wire.requestFrom((int)INA219_ADDR, 2) != 2) return false;
  uint8_t hi = Wire.read();
  uint8_t lo = Wire.read();
  out = ((uint16_t)hi << 8) | lo;
  return true;
}

static void initOptionalINA219() {
  Wire.begin(PIN_I2C_SDA, PIN_I2C_SCL);
  Wire.setClock(400000);
  Wire.beginTransmission(INA219_ADDR);
  if (Wire.endTransmission() == 0) {
    // 32V bus range, +/-320mV shunt gain, 12-bit ADC, continuous shunt+bus
    if (ina219Write16(0x00, 0x399F)) {
      hasINA219 = true;
    }
  }
}

static bool readINA219(float &busVolts, float &currentMa) {
  if (!hasINA219) return false;
  uint16_t rawBus = 0;
  uint16_t rawShunt = 0;
  if (!ina219Read16(0x02, rawBus) || !ina219Read16(0x01, rawShunt)) {
    return false;
  }
  // Bus voltage: bits [15:3], 4mV per LSB
  busVolts = ((rawBus >> 3) * 4.0f) / 1000.0f;
  // Shunt voltage: signed 16-bit, 10uV (0.01mV) per LSB.
  // Standard INA219 board has 0.1 ohm shunt -> I(mA) = V_shunt(mV) / 0.1 = raw * 0.1
  int16_t signedShunt = (int16_t)rawShunt;
  currentMa = signedShunt * 0.1f;
  return true;
}

// ---- Trimmed-Mean Calibrated Millivolt Reader ----
// Reads 24 samples, sorts them, discards 4 lowest & 4 highest to remove ADC spikes.
static float readCalibratedMv(int pin) {
  static const int N = 24;
  static const int TRIM = 4;
  uint32_t samples[N];

  for (int i = 0; i < N; i++) {
    samples[i] = analogReadMilliVolts(pin);
  }

  // Insertion sort (fast for N=24)
  for (int i = 1; i < N; i++) {
    uint32_t key = samples[i];
    int j = i - 1;
    while (j >= 0 && samples[j] > key) {
      samples[j + 1] = samples[j];
      j--;
    }
    samples[j + 1] = key;
  }

  uint32_t sum = 0;
  for (int i = TRIM; i < N - TRIM; i++) {
    sum += samples[i];
  }
  return (float)sum / (float)(N - 2 * TRIM);
}

static void handleSerialCommand(String line) {
  line.trim();
  if (line.length() == 0) return;

  if (line == "PING") {
    Serial.printf("{\"pong\":1,\"fw\":\"1.0.0\",\"board\":\"ESP32-S3\",\"ina\":%d}\n", hasINA219 ? 1 : 0);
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
    if (ms >= 20 && ms <= 500) {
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

  // Configure ESP32-S3 ADC1 with 12-bit resolution & 11dB attenuation (0 - ~3100mV)
  analogReadResolution(12);
  analogSetAttenuation(ADC_11db);
  analogSetPinAttenuation(PIN_VOLT_ADC, ADC_11db);
  analogSetPinAttenuation(PIN_DIODE_ADC, ADC_11db);
  analogSetPinAttenuation(PIN_CURR_ADC, ADC_11db);

  initOptionalINA219();

  // Startup banner
  Serial.printf("{\"ready\":1,\"fw\":\"1.0.0\",\"board\":\"ESP32-S3\",\"ina\":%d}\n", hasINA219 ? 1 : 0);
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

  // 3. Measure & stream JSON telemetry at configured rate
  unsigned long now = millis();
  if (now - lastReportMs >= reportIntervalMs) {
    lastReportMs = now;

    float vMv = readCalibratedMv(PIN_VOLT_ADC);
    float dMv = readCalibratedMv(PIN_DIODE_ADC);
    float iMv = readCalibratedMv(PIN_CURR_ADC);

    float inaV  = 0.0f;
    float inaMa = 0.0f;
    int inaOk   = 0;
    if (hasINA219 && readINA219(inaV, inaMa)) {
      inaOk = 1;
    }

    // Optional hardware buzzer on continuity/short
    if (hwBuzzerEnabled && dMv <= hwShortThresholdMv) {
      digitalWrite(PIN_BUZZER, HIGH);
    } else {
      digitalWrite(PIN_BUZZER, LOW);
    }

    int btnVal = pendingBtnEvent ? 1 : 0;
    pendingBtnEvent = false;

    Serial.printf(
      "{\"v_mv\":%.1f,\"d_mv\":%.1f,\"i_mv\":%.1f,\"ina\":%d,\"ina_v\":%.3f,\"ina_ma\":%.1f,\"btn\":%d,\"ms\":%lu}\n",
      vMv, dMv, iMv, inaOk, inaV, inaMa, btnVal, now
    );
  }
}
