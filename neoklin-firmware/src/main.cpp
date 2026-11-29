#include <Arduino.h>
#include <WiFi.h>
#include <PubSubClient.h>
#include <ArduinoJson.h>
#include <U8g2lib.h>
#include "config.h"

U8G2_SSD1306_128X64_NONAME_F_4W_HW_SPI display(U8G2_R0, 5, 16, 17);

WiFiClient wifiClient;
PubSubClient mqtt(wifiClient);

String topicStatus, topicEvent, topicCommand;

String state = "INITIAL";
int course = 0;
int remainSec = 0;
String errorCode = "ERROR_NO";
String lastCmd = "-";

unsigned long lastPublish = 0;
unsigned long lastDraw = 0;
unsigned long lastMqttTry = 0;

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
  display.setFont(u8g2_font_6x12_tf);
  display.drawStr(0, 10, MACHINE_ID);

  display.setFont(u8g2_font_10x20_tf);
  display.drawStr(0, 34, state.c_str());

  display.setFont(u8g2_font_6x12_tf);
  char buf[32];
  snprintf(buf, sizeof(buf), "Prog:%d  Sisa:%02d:%02d", course, remainSec / 60, remainSec % 60);
  display.drawStr(0, 48, buf);

  String net = String(WiFi.status() == WL_CONNECTED ? "WiFi OK" : "WiFi --") + " | " +
               (mqtt.connected() ? "MQTT OK" : "MQTT --");
  display.drawStr(0, 62, net.c_str());
  display.sendBuffer();
}

String buildStatus(bool online) {
  JsonDocument doc;
  doc["online"] = online;
  doc["state"] = state;
  doc["course"] = course;
  doc["remain"] = remainSec;
  doc["error"] = errorCode;
  doc["reservable"] = (state == "INITIAL" && errorCode == "ERROR_NO");
  doc["payable"] = (state == "RESERVED");
  doc["ts"] = millis() / 1000;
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
  doc["ts"] = millis() / 1000;
  String out;
  serializeJson(doc, out);
  mqtt.publish(topicEvent.c_str(), out.c_str(), false);
}

void onMessage(char *topic, byte *payload, unsigned int length) {
  JsonDocument doc;
  DeserializationError err = deserializeJson(doc, payload, length);
  if (err) {
    Serial.printf("JSON command tidak valid: %s\n", err.c_str());
    return;
  }

  String cmd = doc["cmd"] | "";
  Serial.printf("Command diterima: %s\n", cmd.c_str());
  lastCmd = cmd;

  if (cmd == "ready" || cmd == "courtesy") {
    course = doc["course"] | 1;
    state = "READY";
    remainSec = 0;
    publishEvent("READY", "S", "course " + String(course));
  } else if (cmd == "reserve") {
    state = "RESERVED";
    remainSec = doc["seconds"] | 30;
    publishEvent("RESERVED", "S", "");
  } else if (cmd == "reset") {
    state = "INITIAL";
    course = 0;
    remainSec = 0;
    errorCode = "ERROR_NO";
    publishEvent("INITIAL", "S", "reset");
  } else if (cmd == "find") {
    publishEvent("FIND", "S", "beep");
  } else {
    Serial.println("Command tidak dikenal");
    return;
  }
  publishStatus();
  drawMain();
}

void connectWiFi() {
  WiFi.mode(WIFI_STA);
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
    Serial.println("\nGagal tersambung WiFi");
    drawScreen("WiFi GAGAL", "Cek SSID/password");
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
    publishStatus();
  } else {
    Serial.printf("gagal, rc=%d\n", mqtt.state());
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

  connectWiFi();

  mqtt.setServer(MQTT_HOST, MQTT_PORT);
  mqtt.setBufferSize(512);
  mqtt.setCallback(onMessage);
}

void loop() {
  if (WiFi.status() != WL_CONNECTED) {
    connectWiFi();
  }
  tryConnectMqtt();
  mqtt.loop();

  if (millis() - lastPublish >= 5000) {
    lastPublish = millis();
    publishStatus();
  }
  if (millis() - lastDraw >= 500) {
    lastDraw = millis();
    drawMain();
  }
}