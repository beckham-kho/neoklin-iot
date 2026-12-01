#include <Arduino.h>
#include <WiFi.h>
#include <time.h>
#include <PubSubClient.h>
#include <ArduinoJson.h>
#include <U8g2lib.h>
#include "config.h"

enum State {
  ST_POWEROFF,
  ST_INITIAL,
  ST_RESERVED,
  ST_READY,
  ST_WASHING,
  ST_RINSING,
  ST_SPINNING,
  ST_END,
  ST_ERROR
};

U8G2_SSD1306_128X64_NONAME_F_4W_HW_SPI display(U8G2_R0, 5, 16, 17);

WiFiClient wifiClient;
PubSubClient mqtt(wifiClient);

String topicStatus, topicEvent, topicCommand, topicSettings;

State state = ST_INITIAL;
State resumeState = ST_INITIAL;
int course = 0;
String errorCode = "ERROR_NO";
long phaseRemain = 0;
int speedFactor = 20;
String lastRef = "";
String orderCode = "";

int washMin[4] = {10, 15, 20, 8};
int rinseMin[4] = {3, 3, 4, 3};
int rinseCnt[4] = {2, 2, 3, 2};
int spinMin[4] = {5, 5, 7, 4};
int spinRpm[4] = {800, 800, 1000, 1000};
int priceIdr[4] = {10000, 12000, 15000, 8000};

unsigned long lastPublish = 0;
unsigned long lastDraw = 0;
unsigned long lastMqttTry = 0;
unsigned long lastWifiTry = 0;
unsigned long lastTick = 0;
unsigned long readyAt = 0;
unsigned long endAt = 0;
unsigned long findUntil = 0;
unsigned long reserveUntil = 0;

const char *stateName(State s) {
  switch (s) {
    case ST_POWEROFF: return "POWEROFF";
    case ST_INITIAL: return "INITIAL";
    case ST_RESERVED: return "RESERVED";
    case ST_READY: return "READY";
    case ST_WASHING: return "WASHING";
    case ST_RINSING: return "RINSING";
    case ST_SPINNING: return "SPINNING";
    case ST_END: return "END";
    case ST_ERROR: return "ERROR";
  }
  return "UNKNOWN";
}

bool isRunning(State s) {
  return s == ST_WASHING || s == ST_RINSING || s == ST_SPINNING;
}

long phaseSeconds(State s, int c) {
  int i = c - 1;
  if (i < 0 || i > 3) return 0;
  switch (s) {
    case ST_WASHING: return (long)washMin[i] * 60;
    case ST_RINSING: return (long)rinseMin[i] * rinseCnt[i] * 60;
    case ST_SPINNING: return (long)spinMin[i] * 60;
    default: return 0;
  }
}

long remainingTotal() {
  State eff = (state == ST_ERROR) ? resumeState : state;
  switch (eff) {
    case ST_READY:
      return phaseSeconds(ST_WASHING, course) + phaseSeconds(ST_RINSING, course) +
             phaseSeconds(ST_SPINNING, course);
    case ST_WASHING:
      return phaseRemain + phaseSeconds(ST_RINSING, course) + phaseSeconds(ST_SPINNING, course);
    case ST_RINSING:
      return phaseRemain + phaseSeconds(ST_SPINNING, course);
    case ST_SPINNING:
      return phaseRemain;
    case ST_RESERVED: {
      long diff = (long)(reserveUntil - millis());
      return diff > 0 ? diff / 1000 : 0;
    }
    default:
      return 0;
  }
}

unsigned long nowTs() {
  time_t t = time(nullptr);
  if (t > 1700000000) return (unsigned long)t;
  return millis() / 1000;
}

String buildStatus(bool online) {
  JsonDocument doc;
  doc["online"] = online;
  doc["state"] = stateName(state);
  doc["course"] = course;
  doc["remain"] = remainingTotal();
  doc["error"] = errorCode;
  doc["reservable"] = (state == ST_INITIAL && errorCode == "ERROR_NO");
  doc["payable"] = (state == ST_RESERVED);
  doc["speed"] = speedFactor;
  doc["code"] = orderCode;
  doc["ts"] = nowTs();
  String out;
  serializeJson(doc, out);
  return out;
}

void publishStatus() {
  if (!mqtt.connected()) return;
  mqtt.publish(topicStatus.c_str(), buildStatus(true).c_str(), true);
}

void publishEvent(const String &event, const String &type, const String &detail) {
  if (!mqtt.connected()) return;
  JsonDocument doc;
  doc["event"] = event;
  doc["type"] = type;
  doc["detail"] = detail;
  doc["ts"] = nowTs();
  String out;
  serializeJson(doc, out);
  mqtt.publish(topicEvent.c_str(), out.c_str(), false);
}

void reject(const String &cmd, const String &reason) {
  Serial.printf("Ditolak: %s (%s)\n", cmd.c_str(), reason.c_str());
  publishEvent("CMD_REJECTED", "E", cmd + ": " + reason);
}

void changeState(State s, const String &detail) {
  state = s;
  publishEvent(stateName(s), "S", detail);
  publishStatus();
}

void startPhase(State s) {
  state = s;
  phaseRemain = phaseSeconds(s, course);
  lastTick = millis();
  publishEvent(stateName(s), "S", "course " + String(course));
  publishStatus();
}

void advancePhase() {
  if (state == ST_WASHING) {
    startPhase(ST_RINSING);
  } else if (state == ST_RINSING) {
    startPhase(ST_SPINNING);
  } else if (state == ST_SPINNING) {
    phaseRemain = 0;
    endAt = millis();
    changeState(ST_END, "cycle complete");
  }
}

void clearError(const String &detail) {
  errorCode = "ERROR_NO";
  state = resumeState;
  lastTick = millis();
  publishEvent(stateName(state), "S", detail);
  publishStatus();
}

bool handleSim(const String &action) {
  if (action == "door_open") {
    if (!isRunning(state)) {
      reject("sim", "door_open hanya saat mesin berjalan");
      return false;
    }
    resumeState = state;
    state = ST_ERROR;
    errorCode = "ERROR_DE1";
    publishEvent("ERROR_DE1", "E", "door open");
    publishStatus();
    return true;
  }
  if (action == "door_close") {
    if (state != ST_ERROR || errorCode != "ERROR_DE1") {
      reject("sim", "tidak ada error pintu");
      return false;
    }
    clearError("door closed");
    return true;
  }
  if (action == "unbalance") {
    if (state != ST_SPINNING) {
      reject("sim", "unbalance hanya saat SPINNING");
      return false;
    }
    resumeState = state;
    state = ST_ERROR;
    errorCode = "ERROR_UE";
    publishEvent("ERROR_UE", "E", "unbalanced load");
    publishStatus();
    return true;
  }
  if (action == "clear_error") {
    if (state != ST_ERROR) {
      reject("sim", "tidak ada error");
      return false;
    }
    clearError("error cleared");
    return true;
  }
  reject("sim", "action tidak dikenal");
  return false;
}

void loadArray(JsonVariant v, int *dst) {
  if (!v.is<JsonArray>()) return;
  int i = 0;
  for (JsonVariant x : v.as<JsonArray>()) {
    if (i >= 4) break;
    dst[i++] = x.as<int>();
  }
}

void applySettings(JsonDocument &doc) {
  loadArray(doc["washingTime"], washMin);
  loadArray(doc["rinsingTime"], rinseMin);
  loadArray(doc["rinsingCount"], rinseCnt);
  loadArray(doc["spinTime"], spinMin);
  loadArray(doc["spinSpeed"], spinRpm);
  loadArray(doc["price"], priceIdr);
  Serial.println("Settings diperbarui");
  publishEvent("SETTINGS", "S", "updated");
}

bool validCode(const String &c) {
  if (c.length() == 0) return true;
  if (c.length() > 4) return false;
  for (unsigned int i = 0; i < c.length(); i++) {
    char ch = c[i];
    bool ok = (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9');
    if (!ok) return false;
  }
  return true;
}

void handleCommand(JsonDocument &doc) {
  String cmd = doc["cmd"] | "";
  String ref = doc["ref"] | "";
  String code = doc["code"] | "";
  code.trim();
  code.toUpperCase();

  if (ref.length() > 0 && ref == lastRef) {
    publishEvent("DUPLICATE", "E", cmd + " ref " + ref);
    return;
  }

  bool accepted = false;

  if (cmd == "ready" || cmd == "courtesy") {
    int c = doc["course"] | 1;
    if (state != ST_INITIAL && state != ST_RESERVED) {
      reject(cmd, "mesin tidak siap, state " + String(stateName(state)));
    } else if (c < 1 || c > 4) {
      reject(cmd, "course harus 1-4");
    } else if (!validCode(code)) {
      reject(cmd, "code harus 1-4 karakter A-Z atau 0-9");
    } else if (state == ST_RESERVED && code.length() > 0 && orderCode.length() > 0 && code != orderCode) {
      reject(cmd, "code " + code + " tidak cocok dengan reservasi " + orderCode);
    } else {
      course = c;
      readyAt = millis();
      if (code.length() > 0) orderCode = code;
      int paid = doc["paid"] | 0;
      changeState(ST_READY, "course " + String(c) + " paid " + String(paid) + " ref " + ref + " code " + orderCode);
      accepted = true;
    }
  } else if (cmd == "reserve") {
    int sec = doc["seconds"] | 30;
    if (sec < 5) sec = 5;
    if (sec > 600) sec = 600;
    if (state != ST_INITIAL) {
      reject(cmd, "mesin tidak tersedia, state " + String(stateName(state)));
    } else if (!validCode(code)) {
      reject(cmd, "code harus 1-4 karakter A-Z atau 0-9");
    } else {
      reserveUntil = millis() + (unsigned long)sec * 1000UL;
      orderCode = code;
      changeState(ST_RESERVED, "seconds " + String(sec) + " code " + code);
      accepted = true;
    }
  } else if (cmd == "reset") {
    orderCode = "";
    course = 0;
    errorCode = "ERROR_NO";
    phaseRemain = 0;
    changeState(ST_INITIAL, "reset");
    accepted = true;
  } else if (cmd == "find") {
    findUntil = millis() + 5000;
    publishEvent("FIND", "S", "display flash");
    accepted = true;
  } else if (cmd == "speed") {
    int f = doc["factor"] | 0;
    if (f < 1 || f > 600) {
      reject(cmd, "factor harus 1-600");
    } else {
      speedFactor = f;
      lastTick = millis();
      publishEvent("SPEED", "S", String(f));
      publishStatus();
      accepted = true;
    }
  } else if (cmd == "sim") {
    String action = doc["action"] | "";
    accepted = handleSim(action);
  } else {
    reject(cmd, "command tidak dikenal");
  }

  if (accepted && ref.length() > 0) lastRef = ref;
}

void onMessage(char *topic, byte *payload, unsigned int length) {
  JsonDocument doc;
  DeserializationError err = deserializeJson(doc, payload, length);
  if (err) {
    Serial.printf("JSON tidak valid: %s\n", err.c_str());
    return;
  }

  String t(topic);
  Serial.printf("Pesan di %s\n", t.c_str());

  if (t == topicSettings) {
    applySettings(doc);
  } else if (t == topicCommand) {
    handleCommand(doc);
  }
}

void drawScreen(const String &line1, const String &line2 = "", const String &line3 = "") {
  display.clearBuffer();
  display.setFont(u8g2_font_6x12_tf);
  display.drawStr(0, 10, line1.c_str());
  display.drawStr(0, 26, line2.c_str());
  display.drawStr(0, 42, line3.c_str());
  display.sendBuffer();
}

void drawMain() {
  display.clearBuffer();

  if (millis() < findUntil && ((millis() / 300) % 2 == 0)) {
    display.drawBox(0, 0, 128, 64);
    display.setDrawColor(0);
    display.setFont(u8g2_font_10x20_tf);
    display.drawStr(14, 38, "MESIN INI!");
    display.setDrawColor(1);
    display.sendBuffer();
    return;
  }

  display.setFont(u8g2_font_6x12_tf);
  display.drawStr(0, 10, MACHINE_ID);
  char sp[10];
  snprintf(sp, sizeof(sp), "x%d", speedFactor);
  display.drawStr(128 - display.getStrWidth(sp), 10, sp);

  display.setFont(u8g2_font_10x20_tf);
  display.drawStr(0, 34, stateName(state));
  if (orderCode.length() > 0) {
    display.drawStr(128 - display.getStrWidth(orderCode.c_str()), 34, orderCode.c_str());
  }

  display.setFont(u8g2_font_6x12_tf);
  long r = remainingTotal();
  char buf[32];
  if (state == ST_ERROR) {
    snprintf(buf, sizeof(buf), "%s P%d %ld:%02ld", errorCode.c_str(), course, r / 60, r % 60);
  } else {
    snprintf(buf, sizeof(buf), "Prog:%d  Sisa:%ld:%02ld", course, r / 60, r % 60);
  }
  display.drawStr(0, 48, buf);

  String net = String(WiFi.status() == WL_CONNECTED ? "WiFi OK" : "WiFi --") + " | " +
               (mqtt.connected() ? "MQTT OK" : "MQTT --");
  display.drawStr(0, 62, net.c_str());
  display.sendBuffer();
}

void connectWiFi() {
  WiFi.mode(WIFI_STA);
  WiFi.setAutoReconnect(true);
  WiFi.begin(WIFI_SSID, WIFI_PASS);
  Serial.printf("Menyambung WiFi %s", WIFI_SSID);

  unsigned long start = millis();
  while (WiFi.status() != WL_CONNECTED && millis() - start < 20000) {
    delay(500);
    Serial.print(".");
    drawScreen("Menyambung WiFi...", WIFI_SSID);
  }

  if (WiFi.status() == WL_CONNECTED) {
    Serial.printf("\nTersambung. IP ESP32: %s\n", WiFi.localIP().toString().c_str());
    drawScreen("WiFi tersambung", WiFi.localIP().toString());
    delay(800);
  } else {
    Serial.println("\nGagal tersambung WiFi, mesin tetap berjalan offline");
    drawScreen("WiFi GAGAL", "Mode offline");
    delay(1500);
  }
}

void tryConnectMqtt() {
  if (WiFi.status() != WL_CONNECTED || mqtt.connected()) return;
  if (millis() - lastMqttTry < 3000) return;
  lastMqttTry = millis();

  String clientId = String("esp32-") + MACHINE_ID;
  String lwt = buildStatus(false);

  Serial.print("Menyambung MQTT... ");
  bool ok = mqtt.connect(clientId.c_str(), nullptr, nullptr,
                         topicStatus.c_str(), 1, true, lwt.c_str());
  if (ok) {
    Serial.println("OK");
    mqtt.subscribe(topicCommand.c_str(), 1);
    mqtt.subscribe(topicSettings.c_str(), 1);
    publishStatus();
  } else {
    Serial.printf("gagal, rc=%d\n", mqtt.state());
  }
}

void machineLoop() {
  unsigned long now = millis();

  if (state == ST_READY && now - readyAt >= 2000) {
    startPhase(ST_WASHING);
  }

  if (state == ST_RESERVED && (long)(now - reserveUntil) >= 0) {
    orderCode = "";
    changeState(ST_INITIAL, "reserve expired");
  }

  if (state == ST_END && now - endAt >= 15000) {
    course = 0;
    orderCode = "";
    changeState(ST_INITIAL, "auto return");
  }

  if (isRunning(state)) {
    while (millis() - lastTick >= 1000) {
      lastTick += 1000;
      phaseRemain -= speedFactor;
      while (isRunning(state) && phaseRemain <= 0) {
        advancePhase();
      }
      if (!isRunning(state)) break;
    }
  }
}

void setup() {
  Serial.begin(115200);
  delay(300);

  display.begin();
  drawScreen("Laundry IoT", "Booting...");

  String base = String("laundry/") + OUTLET_ID + "/" + MACHINE_ID;
  topicStatus = base + "/status";
  topicEvent = base + "/event";
  topicCommand = base + "/command";
  topicSettings = base + "/settings";

  connectWiFi();
  configTime(0, 0, "pool.ntp.org", "time.google.com");

  mqtt.setServer(MQTT_HOST, MQTT_PORT);
  mqtt.setBufferSize(768);
  mqtt.setCallback(onMessage);
}

void loop() {
  if (WiFi.status() != WL_CONNECTED && millis() - lastWifiTry > 15000) {
    lastWifiTry = millis();
    WiFi.reconnect();
  }

  tryConnectMqtt();
  mqtt.loop();
  machineLoop();

  if (millis() - lastPublish >= 5000) {
    lastPublish = millis();
    publishStatus();
  }
  if (millis() - lastDraw >= 300) {
    lastDraw = millis();
    drawMain();
  }
}