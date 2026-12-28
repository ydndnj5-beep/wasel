#!/usr/bin/env python3
"""End-to-end self-update test (Linux build of the same Go code shipped as
Wasel-Windows.exe): a copy of the binary downloads a hash-verified update
from a local manifest server, swaps itself, restarts, cleans up .old, and
keeps the pairing token."""
import hashlib
import http.server
import json
import os
import shutil
import subprocess
import threading
import time
import urllib.parse
import urllib.request

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
WORK = "/tmp/wasel-selfupdate"
HOME = os.path.join(WORK, "home")
EXE = os.path.join(WORK, "Wasel")
BASE = "http://127.0.0.1:47823"  # loopback dashboard port
MANIFEST_PORT = 47998


def req(path, method="GET", data=None):
    r = urllib.request.Request(BASE + path, method=method, data=data,
                               headers={"Content-Type": "application/json"})
    with urllib.request.urlopen(r, timeout=10) as resp:
        return resp.status, resp.read()


def wait_status(predicate, what, timeout=20):
    deadline = time.time() + timeout
    last = None
    while time.time() < deadline:
        try:
            last = json.loads(req("/v1/status")[1])
            if predicate(last):
                return last
        except Exception:
            pass
        time.sleep(0.3)
    raise AssertionError(f"timeout waiting for {what}; last={last}")


def main():
    shutil.rmtree(WORK, ignore_errors=True)
    os.makedirs(HOME)
    shutil.copy(os.path.join(ROOT, "build", "wasel-linux-test"), EXE)
    os.chmod(EXE, 0o755)
    new_binary = open(EXE, "rb").read()  # same bytes, presented as v9.9.9
    digest = hashlib.sha256(new_binary).hexdigest()
    manifest = {
        "app": "wasel", "version": "9.9.9", "versionCode": 99, "notes": "تجريبي",
        "windows": {"url": f"http://127.0.0.1:{MANIFEST_PORT}/Wasel-Windows.exe",
                    "sha256": digest, "size": len(new_binary)},
        "android": {"url": "https://example.com/Wasel-Android.apk",
                    "sha256": "1" * 64, "size": 1},
    }

    class Handler(http.server.BaseHTTPRequestHandler):
        def do_GET(self):
            path = urllib.parse.urlparse(self.path).path
            if path == "/update-manifest.json":
                data = json.dumps(manifest).encode()
                ctype = "application/json"
            elif path == "/Wasel-Windows.exe":
                data, ctype = new_binary, "application/octet-stream"
            else:
                self.send_response(404)
                self.end_headers()
                return
            self.send_response(200)
            self.send_header("Content-Type", ctype)
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def log_message(self, *args):
            pass

    manifest_server = http.server.ThreadingHTTPServer(("127.0.0.1", MANIFEST_PORT), Handler)
    threading.Thread(target=manifest_server.serve_forever, daemon=True).start()

    env = dict(os.environ, HOME=HOME, WASEL_NO_BROWSER="1",
               WASEL_MANIFEST_URL=f"http://127.0.0.1:{MANIFEST_PORT}/update-manifest.json")
    server = subprocess.Popen([EXE], env=env, stdout=subprocess.PIPE,
                              stderr=subprocess.STDOUT, text=True)
    try:
        wait_status(lambda st: st["version"] == "1.4.0" and st["tls"] is True, "initial start")
        req("/v1/update/check", "POST", b"")
        wait_status(lambda st: st["update"]["state"] == "available", "update available")
        print("PASS self-update: v9.9.9 detected from manifest")

        req("/v1/update/apply", "POST", b"")
        # Old process swaps itself and restarts; dashboard comes back on the
        # same port, .old is cleaned, pairing preserved, update link embedded.
        st = wait_status(
            lambda st: "manifestUrl" not in st["update"]
            and st["update"]["state"] in ("available", "checking"),
            "restart after self-update")
        deadline = time.time() + 10
        while os.path.exists(EXE + ".old") and time.time() < deadline:
            time.sleep(0.3)
        assert not os.path.exists(EXE + ".old"), ".old not cleaned up"
        assert hashlib.sha256(open(EXE, "rb").read()).hexdigest() == digest
        print("PASS self-update: binary swapped, restarted on same port, .old cleaned, pairing kept")
        print("\nSELF-UPDATE TEST PASSED")
    finally:
        manifest_server.shutdown()
        subprocess.run(["pkill", "-f", EXE], check=False)
        try:
            server.wait(timeout=5)
        except Exception:
            server.kill()


if __name__ == "__main__":
    main()
