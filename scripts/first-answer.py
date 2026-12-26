"""MIK-11818 WHY.1: where the seconds of a first question go. usage: 11818-first-answer.py <trvl> <label>
A new home folder per question, usage counting off, one proxy that notes when each host is asked and last answers."""
import json
import os
import socket
import subprocess
import sys
import tempfile
import threading
import time

trvl, label = sys.argv[1], sys.argv[2]
QUESTIONS = [
    ("flight", ["flights", "HEL", "BCN", "2027-03-18"]),
    ("hotel", ["hotels", "Barcelona", "--checkin", "2027-03-18", "--checkout", "2027-03-21"]),
    ("train", ["ground", "Paris", "Lyon", "2027-01-20", "--type", "train"]),
]
calls = []
start = 0.0


def pump(a, b, row):
    try:
        while data := a.recv(65536):
            b.sendall(data)
            if row:
                row["last"], row["bytes"] = time.time() - start, row["bytes"] + len(data)
    except OSError:
        pass
    for s in (a, b):
        try:
            s.shutdown(socket.SHUT_RDWR)
        except OSError:
            pass


def serve(client):
    head = b""
    while b"\r\n\r\n" not in head:
        data = client.recv(4096)
        if not data:
            return
        head += data
    method, target = head.split(b" ")[:2]
    if method != b"CONNECT":
        client.sendall(b"HTTP/1.1 501 no\r\n\r\n")
        return
    host, port = target.decode().rsplit(":", 1)
    row = {"host": host, "first": time.time() - start, "last": time.time() - start, "bytes": 0}
    calls.append(row)
    try:
        far = socket.create_connection((host, int(port)), 20)
        far.settimeout(None)
    except OSError as e:
        row["failed"] = str(e)
        client.sendall(b"HTTP/1.1 502 no\r\n\r\n")
        return
    client.sendall(b"HTTP/1.1 200 ok\r\n\r\n")
    threading.Thread(target=pump, args=(client, far, None), daemon=True).start()
    pump(far, client, row)


def accept():
    while True:
        c, _ = desk.accept()
        threading.Thread(target=serve, args=(c,), daemon=True).start()


desk = socket.create_server(("127.0.0.1", 0))
threading.Thread(target=accept, daemon=True).start()
proxy = "http://127.0.0.1:%d" % desk.getsockname()[1]

for name, args in QUESTIONS:
    calls.clear()
    with tempfile.TemporaryDirectory() as home:
        env = {"PATH": os.environ["PATH"], "HOME": home, "HTTPS_PROXY": proxy, "HTTP_PROXY": proxy,
               "TRVL_NO_TELEMETRY": "1", "TRVL_ALLOW_PRIVATE_PROXY": "1", "DO_NOT_TRACK": "1", "TRVL_NO_BROWSER_COOKIES": "1"}
        start = time.time()
        try:
            r = subprocess.run([trvl, *args, "--format", "json"], capture_output=True, text=True, env=env, timeout=150)
            out, err, code = r.stdout, r.stderr, r.returncode
        except subprocess.TimeoutExpired:
            out, err, code = "", "", "stopped at 150 s"
        took = time.time() - start
    try:
        body = json.loads(out)
    except ValueError:
        body = {}
    body = body if isinstance(body, dict) else {}
    print(f"\n## {label}: {name} | {took:.1f} s | exit {code} | results {body.get('count')}")
    for s in body.get("provider_statuses") or []:
        print("  source", s.get("id"), s.get("status"), s.get("results", 0), (s.get("error") or "")[:110])
    for c in sorted(calls, key=lambda c: -c["last"])[:14]:
        print(f"  {c['first']:6.1f} -> {c['last']:6.1f} s {c['bytes']:>9} B  {c['host']} {c.get('failed', '')}")
    if not body:
        print("  said:", (out + err)[-400:].replace("\n", " / "))
    sys.stdout.flush()
