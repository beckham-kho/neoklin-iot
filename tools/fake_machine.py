#!/usr/bin/env python3
import argparse
import json
import threading
import time

import paho.mqtt.client as mqtt

parser = argparse.ArgumentParser(description="Simulator mesin cuci untuk menguji backend tanpa ESP32")
parser.add_argument("--host", default="localhost")
parser.add_argument("--port", type=int, default=1883)
parser.add_argument("--outlet", default="outlet01")
parser.add_argument("--machine", default="machine01")
parser.add_argument("--phase", type=float, default=1.0, help="pengali durasi fase (default 1 = 6 dtk cuci, 4 bilas, 4 spin)")
args = parser.parse_args()

base = f"laundry/{args.outlet}/{args.machine}"
lock = threading.Lock()

PHASE_SECONDS = {"WASHING": 6 * args.phase, "RINSING": 4 * args.phase, "SPINNING": 4 * args.phase}
NEXT_PHASE = {"WASHING": "RINSING", "RINSING": "SPINNING", "SPINNING": "END"}

m = {
    "state": "INITIAL",
    "course": 0,
    "remain": 0,
    "error": "ERROR_NO",
    "code": "",
    "speed": 20,
    "resume": "INITIAL",
    "deadline": 0.0,
    "paused_left": 0.0,
}
last_ref = ""


def now():
    return int(time.time())


def status_payload(online=True):
    return json.dumps({
        "online": online,
        "state": m["state"],
        "course": m["course"],
        "remain": int(remaining()),
        "error": m["error"],
        "reservable": m["state"] == "INITIAL" and m["error"] == "ERROR_NO",
        "payable": m["state"] == "RESERVED",
        "speed": m["speed"],
        "code": m["code"],
        "ts": now(),
    })


def remaining():
    if m["state"] in PHASE_SECONDS or m["state"] in ("RESERVED", "END"):
        return max(0.0, m["deadline"] - time.time())
    if m["state"] == "ERROR":
        return m["paused_left"]
    return 0


def publish_status():
    client.publish(f"{base}/status", status_payload(), qos=1, retain=True)


def event(name, etype, detail):
    client.publish(f"{base}/event", json.dumps({"event": name, "type": etype, "detail": detail, "ts": now()}), qos=1)
    print(f"event {name} [{etype}] {detail}", flush=True)


def reject(cmd, reason):
    event("CMD_REJECTED", "E", f"{cmd}: {reason}")


def change(state, detail):
    m["state"] = state
    event(state, "S", detail)
    publish_status()


def start_phase(state):
    m["state"] = state
    m["deadline"] = time.time() + PHASE_SECONDS[state]
    event(state, "S", f"course {m['course']}")
    publish_status()


def clear_to_initial(detail):
    m["course"] = 0
    m["code"] = ""
    m["error"] = "ERROR_NO"
    change("INITIAL", detail)


def handle(doc):
    global last_ref
    cmd = doc.get("cmd", "")
    ref = doc.get("ref", "") or ""
    code = (doc.get("code", "") or "").strip().upper()

    if ref and ref == last_ref:
        event("DUPLICATE", "E", f"{cmd} ref {ref}")
        return

    accepted = False
    if cmd in ("ready", "courtesy"):
        course = doc.get("course", 1)
        if m["state"] not in ("INITIAL", "RESERVED"):
            reject(cmd, f"mesin tidak siap, state {m['state']}")
        elif not 1 <= course <= 4:
            reject(cmd, "course harus 1-4")
        elif m["state"] == "RESERVED" and code and m["code"] and code != m["code"]:
            reject(cmd, f"code {code} tidak cocok dengan reservasi {m['code']}")
        else:
            m["course"] = course
            if code:
                m["code"] = code
            m["deadline"] = time.time() + 1
            change("READY", f"course {course} paid {doc.get('paid', 0)} ref {ref} code {m['code']}")
            accepted = True
    elif cmd == "reserve":
        if m["state"] != "INITIAL":
            reject(cmd, f"mesin tidak tersedia, state {m['state']}")
        else:
            sec = max(5, min(600, doc.get("seconds", 30)))
            m["code"] = code
            m["deadline"] = time.time() + sec
            change("RESERVED", f"seconds {sec} code {code}")
            accepted = True
    elif cmd == "reset":
        clear_to_initial("reset")
        accepted = True
    elif cmd == "find":
        event("FIND", "S", "display flash")
        accepted = True
    elif cmd == "speed":
        f = doc.get("factor", 0)
        if 1 <= f <= 600:
            m["speed"] = f
            event("SPEED", "S", str(f))
            publish_status()
            accepted = True
        else:
            reject(cmd, "factor harus 1-600")
    elif cmd == "sim":
        action = doc.get("action", "")
        running = m["state"] in PHASE_SECONDS
        if action == "door_open":
            if not running:
                reject("sim", "door_open hanya saat mesin berjalan")
            else:
                m["resume"] = m["state"]
                m["paused_left"] = remaining()
                m["error"] = "ERROR_DE1"
                m["state"] = "ERROR"
                event("ERROR_DE1", "E", "door open")
                publish_status()
                accepted = True
        elif action == "unbalance":
            if m["state"] != "SPINNING":
                reject("sim", "unbalance hanya saat SPINNING")
            else:
                m["resume"] = m["state"]
                m["paused_left"] = remaining()
                m["error"] = "ERROR_UE"
                m["state"] = "ERROR"
                event("ERROR_UE", "E", "unbalanced load")
                publish_status()
                accepted = True
        elif action in ("door_close", "clear_error"):
            if m["state"] != "ERROR" or (action == "door_close" and m["error"] != "ERROR_DE1"):
                reject("sim", "tidak ada error yang bisa dibersihkan")
            else:
                m["error"] = "ERROR_NO"
                m["state"] = m["resume"]
                m["deadline"] = time.time() + m["paused_left"]
                event(m["state"], "S", "error cleared")
                publish_status()
                accepted = True
        else:
            reject("sim", "action tidak dikenal")
    else:
        reject(cmd, "command tidak dikenal")

    if accepted and ref:
        last_ref = ref


def on_connect(c, userdata, flags, reason_code, properties):
    print("tersambung ke broker", flush=True)
    c.subscribe(f"{base}/command", qos=1)
    with lock:
        publish_status()


def on_message(c, userdata, msg):
    try:
        doc = json.loads(msg.payload)
    except ValueError:
        return
    print(f"command {doc}", flush=True)
    with lock:
        handle(doc)


def ticker():
    last_status = 0.0
    while True:
        time.sleep(0.5)
        with lock:
            st = m["state"]
            t = time.time()
            if st == "READY" and t >= m["deadline"]:
                start_phase("WASHING")
            elif st in PHASE_SECONDS and t >= m["deadline"]:
                nxt = NEXT_PHASE[st]
                if nxt == "END":
                    m["deadline"] = t + 5
                    change("END", "cycle complete")
                else:
                    start_phase(nxt)
            elif st == "END" and t >= m["deadline"]:
                clear_to_initial("auto return")
            elif st == "RESERVED" and t >= m["deadline"]:
                clear_to_initial("reserve expired")
            if t - last_status >= 2:
                last_status = t
                publish_status()


client = mqtt.Client(mqtt.CallbackAPIVersion.VERSION2, client_id=f"fake-{args.machine}")
client.will_set(f"{base}/status", status_payload(False), qos=1, retain=True)
client.on_connect = on_connect
client.on_message = on_message
client.connect(args.host, args.port, 30)
threading.Thread(target=ticker, daemon=True).start()
print(f"simulator {base} berjalan, Ctrl+C untuk berhenti", flush=True)
try:
    client.loop_forever()
except KeyboardInterrupt:
    client.publish(f"{base}/status", status_payload(False), qos=1, retain=True).wait_for_publish()
    client.disconnect()
