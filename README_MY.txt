======================================================================
  MYM-PC ESP32-S3 Multimeter v2.0 — JTX A9 Pro Phone Repair Edition
======================================================================

JTXTOOLS A9 ပုံစံ ဖုန်းပြင်ဆိုင်သုံး ESP32-S3 USB PC Multimeter v2.0 ဖြစ်ပါတယ်။

v2.0 အသစ်ပါဝင်လာသော Feature များ:
  1. Transparent Floating Overlay (🪟 Float Overlay)
     - Borneo Schematics / ZXW / XinZhiZao ပေါ်မှာ အကြည်ရောင် ဖောက်ပြီး
       Always-on-Top + Opacity Slider + Click-Through နဲ့ တိုက်ရိုက်တင်ကြည့်နိုင်!
  2. 100 Hz (0.01s) High-Speed Diode Auto-Trigger + 8-Slot History Strip
     - Pin တစ်ခုထောက်တာနဲ့ ခလုတ်မနှိပ်ဘဲ အလိုအလျောက် Capture မှတ်ပေးမယ်!
  3. Dual Analog Pointer Needle Gauges + Dual Voltage/Current Oscilloscope
  4. Power & Charging Analyzer (V / A / W / Timer / mAh / mWh)
  5. ESP32-S3 Firmware v2.0 — Auto-Detects INA226 (16-bit 0.1mA), INA219, ADS1115!

----------------------------------------------------------------------
၁။ 1-Click Web Flasher ဖြင့် ESP32-S3 Flash လုပ်နည်း (အလွယ်ဆုံး)
----------------------------------------------------------------------
  Chrome / Edge မှာ ဖွင့်ပါ:
  https://chit785786689-pixel.github.io/esp32-web-flasher/#multimeter
  -> ESP32-S3 USB-C ကြိုးထိုး (2 ပေါက်ပါရင် "USB" ပေါက်မှာထိုး)
  -> "Flash ESP32-S3 Multimeter" နှိပ် -> COM Port ရွေး!

----------------------------------------------------------------------
၂။ ESP32-S3 Hardware ဆက်သွယ်ပုံ (အနည်းဆုံး Resistor ၄ လုံး)
----------------------------------------------------------------------
  [1] DC Voltage (0-33V): RED Probe -> 100kΩ -> GPIO4 -> 10kΩ -> GND
  [2] Diode / Short / Ω : 3.3V -> 1kΩ (သို့ 2.2kΩ) -> DIODE Probe -> 1kΩ -> GPIO5
  [3] Black Probe (COM) : ESP32 GND -> BLACK Probe
  [4] Optional Current  : GPIO6 -> 1Ω (2W) Shunt -> GND
      (သို့ Pro Upgrade: INA226 / INA219 / ADS1115 -> GPIO8 SDA, GPIO9 SCL)

----------------------------------------------------------------------
၃။ Keyboard Shortcuts
----------------------------------------------------------------------
  1-5   : Mode ပြောင်းရန် (Diode / Analog Gauge / Power mAh / Ohm / All)
  O     : Borneo / ZXW Transparent Float Overlay ဖွင့်ရန်
  Space : HOLD
  R     : REL Zero
  M     : PC Speaker Beep Mute/Unmute
  C     : Board Check Pin မှတ်ရန် (သို့ ESP32 BOOT ခလုတ်)

⚠️ SAFETY: DC Low Voltage (0-33V) သီးသန့် — 220V AC မီးလိုင်း လုံးဝ မတိုင်းပါနဲ့!
======================================================================
