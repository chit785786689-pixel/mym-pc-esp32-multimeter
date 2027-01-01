============================================================
  MYM-PC ESP32-S3 Multimeter v1.0 (Phone Repair Edition)
============================================================

ဖုန်းပြင်ဆိုင်သုံး ESP32-S3 USB PC Multimeter ဖြစ်ပါတယ်။
ESP32-S3 Board + Resistor (၃-၄) လုံးတည်းနဲ့ ဖုန်း Motherboard စစ်ဖို့
Diode Mode (GR), Short Buzzer, DC Voltage (0-33V), Ohm နဲ့ Boot Current Graph တွေကို
PC မျက်နှာပြင်မှာ ဂဏန်းကြီးကြီးနဲ့ တိုက်ရိုက်ကြည့်နိုင်ပါတယ်။

------------------------------------------------------------
၁။ ESP32-S3 မှာ Firmware တင်နည်း (Arduino IDE)
------------------------------------------------------------
1. Arduino IDE မှာ firmware\esp32s3_multimeter.ino ကို ဖွင့်ပါ။
   (Library အပို လုံးဝ Install လုပ်စရာမလိုပါ!)
2. Tools -> Board -> esp32 -> "ESP32S3 Dev Module" ကို ရွေးပါ။
3. Tools -> USB CDC On Boot -> "Enabled" ကို မဖြစ်မနေ ရွေးပါ!
   (ဒါမဖွင့်ရင် USB-C ကနေ COM Port data မထွက်ပါ)
4. ESP32-S3 ကို USB-C ကြိုးထိုးပြီး Upload လုပ်ပါ။
   (Upload ပြီးရင် Arduino Serial Monitor ကို ပိတ်ထားပါ)

------------------------------------------------------------
၂။ ESP32-S3 Hardware ဆက်သွယ်ပုံ (အနည်းဆုံး Resistor ၄ လုံး)
------------------------------------------------------------
[A] DC Voltage Channel (0V - 33V) — Battery / USB 5V-20V / Backlight
    RED Probe (V+) ---> [100kΩ] ---> GPIO4 ---> [10kΩ] ---> GND
    (+ Optional: 3.3V Zener Diode ကို GPIO4 မှ GND သို့ တပ်နိုင်)

[B] Diode / Short / Ohm Channel — ဖုန်းဘုတ် GR စစ်ရန် (အသုံးအများဆုံး!)
    3.3V ---> [1kΩ] ---> DIODE Probe ---> [1kΩ] ---> GPIO5

    * ဖုန်းဘုတ်စစ်တဲ့အခါ (Battery & Charger လုံးဝဖြုတ်ထားပါ):
      - DIODE Probe (+) ကို ဖုန်းဘုတ် GND မှာ ထောက်ပါ
      - BLACK Probe (GND) ကို စစ်ချင်တဲ့ Pin / IC ခြေထောက်မှာ ထောက်ပါ
      - Short (<0.060V) ဆို PC Speaker ကနေ ချက်ချင်း "တီ" အသံမြည်ပါမယ်!

[C] Optional Current / Boot Curve (မတပ်လည်း Volt/Diode/Ohm သုံးလို့ရ)
    - Shunt နည်း: GPIO6 မှာ 1Ω (2W) Shunt Resistor ခံပြီး GND ချိတ်ပါ
    - INA219 နည်း: INA219 Module ကို GPIO8 (SDA), GPIO9 (SCL) မှာတပ်ရုံနဲ့
      အလိုအလျောက် Auto-Detect ဖြစ်ပြီး mA/W ပိုတိကျစွာ ဖတ်ပေးပါမယ်။

[D] Common Black Probe
    ESP32-S3 GND ---> BLACK Probe (COM)

------------------------------------------------------------
၃။ PC App အသုံးပြုနည်း
------------------------------------------------------------
1. MYM-PC-ESP32-Multimeter.exe ကို Double-click နှိပ်ဖွင့်ပါ။
2. COM Port ရွေးပြီး "Connect" နှိပ်ပါ။
   (ESP32 မတပ်သေးခင် "Demo" ခလုတ်နှိပ်ပြီး စမ်းကြည့်လို့ရပါတယ်)
3. Shortcuts:
   - 1 / 2 / 3 / 4 / 5 : Mode ပြောင်းရန်
   - Space             : HOLD
   - R                 : REL (Zero Offset)
   - M                 : PC Beep Mute/Unmute
   - C (သို့ ESP32 ပေါ်က BOOT ခလုတ်) : Board Check ဇယားထဲ Pin တန်ဖိုး ချက်ချင်းမှတ်ရန်

------------------------------------------------------------
⚠️ ဘေးကင်းရေး သတိပြုရန် (SAFETY)
------------------------------------------------------------
- DC Low Voltage (0V - 33V) အတွက်သာ သုံးပါ။
- 220V AC မီးလိုင်းကို လုံးဝ မတိုင်းပါနဲ့!
- Diode/Ohm တိုင်းချိန် ဖုန်းဘုတ် Battery နှင့် Charger ဖြုတ်ထားပါ။
- PC USB ချိတ်ထားချိန် အဲဒီ PC USB နဲ့ အားသွင်းထားတဲ့ ဖုန်းကို
  တိုက်ရိုက် Voltage မတိုင်းပါနဲ့ (GND ချင်းတိုက်နိုင်ပါတယ်)။
============================================================
