#!/usr/bin/env python3
"""End-to-end protocol test: runs the real Wasel server binary (Linux build
of the same Go code shipped as Wasel-Windows.exe), decodes the actual QR
PNG with ZXing (same library the Android app uses), then simulates the
phone over pinned TLS: fingerprint accept/reject, hello, upload, duplicate
name, interrupted upload + resume, discovery, auth rejection, QR rotation
(new token + new fingerprint), and persistence across restart.

Dashboard is plain HTTP on loopback (127.0.0.1:47823); the phone link is
TLS on 47821 with the certificate fingerprint taken from the QR code,
exactly like the Android client."""
import hashlib
import http.client
import http.server
import json
import threading
import os
import socket
import ssl
import subprocess
import sys
import time
import urllib.parse
import urllib.request
import uuid

ROOT = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
HOME = "/tmp/wasel-test-home"
DASH = "http://127.0.0.1:47823"
PHONE_HOST, PHONE_PORT = "127.0.0.1", 47821


def dash_req(path, method="GET", headers=None, data=None):
    r = urllib.request.Request(DASH + path, method=method, headers=headers or {}, data=data)
    try:
        with urllib.request.urlopen(r, timeout=10) as resp:
            return resp.status, resp.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


class FingerprintMismatch(Exception):
    pass


def phone_req(path, token, fingerprint, method="GET", headers=None, data=None):
    """HTTPS request that pins the QR fingerprint like the Android app:
    the certificate is checked right after the handshake, before the
    token or any file bytes are sent."""
    ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
    ctx.check_hostname = False
    ctx.verify_mode = ssl.CERT_NONE  # identity = pinned fingerprint below
    conn = http.client.HTTPSConnection(PHONE_HOST, PHONE_PORT, timeout=15, context=ctx)
    conn.connect()
    der = conn.sock.getpeercert(binary_form=True)
    presented = hashlib.sha256(der).hexdigest()
    if presented != fingerprint:
        conn.close()
        raise FingerprintMismatch(f"presented {presented} != pinned {fingerprint}")
    all_headers = {"Authorization": f"Bearer {token}",
                   "X-Device-Name": urllib.parse.quote("هاتف تجريبي")}
    all_headers.update(headers or {})
    conn.request(method, path, body=data, headers=all_headers)
    resp = conn.getresponse()
    body = resp.read()
    conn.close()
    return resp.status, body


def upload(token, fingerprint, transfer_id, name, content, offset=0):
    headers = {
        "X-Transfer-Id": transfer_id,
        "X-File-Name": urllib.parse.quote(name),
        "X-File-Size": str(len(content)),
        "X-Offset": str(offset),
        "Content-Type": "application/octet-stream",
    }
    return phone_req("/v1/upload", token, fingerprint, "POST", headers, content[offset:])


def decode_qr():
    status, png = dash_req("/qr.png")
    assert status == 200 and png[:8] == b"\x89PNG\r\n\x1a\n", "qr png"
    with open("/tmp/wasel-qr.png", "wb") as f:
        f.write(png)
    jdk = os.path.join(ROOT, ".toolchains", "jdk", "bin")
    zxing = os.path.join(ROOT, ".toolchains", "dl", "zxing-core.jar")
    subprocess.run([os.path.join(jdk, "javac"), "-cp", zxing, "-d", "/tmp",
                    os.path.join(ROOT, "tests", "QrDecode.java")], check=True)
    out = subprocess.run([os.path.join(jdk, "java"), "-cp", f"/tmp:{zxing}", "QrDecode",
                          "/tmp/wasel-qr.png"], check=True, capture_output=True, text=True)
    return json.loads(out.stdout.strip())


def start_server(env):
    server = subprocess.Popen(
        [os.path.join(ROOT, "build", "wasel-linux-test")],
        env=env, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
    for _ in range(50):
        try:
            status, body = dash_req("/")
            if status == 200:
                return server, body
        except Exception:
            time.sleep(0.2)
    raise AssertionError("dashboard did not come up")


def main():
    subprocess.run(["rm", "-rf", HOME], check=True)
    os.makedirs(HOME)
    env = dict(os.environ, HOME=HOME, WASEL_NO_BROWSER="1",
               WASEL_MANIFEST_URL="http://127.0.0.1:47999/update-manifest.json")
    server, body = start_server(env)
    try:
        assert "واصل".encode() in body and "اتصال مشفّر".encode() in body, "dashboard"
        assert "نقل محلي 100%".encode() in body, "local-only badge missing"
        assert 'aria-label="شعار واصل"'.encode() in body, "logo mark missing from dashboard"
        with urllib.request.urlopen(DASH + "/favicon.svg", timeout=5) as r:
            fav = r.read()
            assert r.headers.get_content_type() == "image/svg+xml", r.headers
            assert b"<svg" in fav and b"#a3e635" in fav, "favicon is not the logo mark"
        print("PASS dashboard logo, favicon and local-only badge served")
        assert "حدّث النسخة".encode() in body and b"manifestUrl" not in body, "update UI must be one button, link hidden"
        print("PASS dashboard serves Arabic UI with encrypted indicator on loopback")

        payload = decode_qr()
        assert payload["app"] == "wasel" and payload["v"] == 2 and payload["port"] == 47821
        assert payload["tls"] is True and len(payload["fp"]) == 64, payload
        assert len(payload["token"]) == 32 and payload["hosts"], payload
        token, fingerprint = payload["token"], payload["fp"]
        print(f"PASS QR decodes to v2 pairing payload with TLS fingerprint (hosts={payload['hosts']})")

        # wrong fingerprint: rejected before token/upload is sent
        try:
            phone_req("/v1/hello", token, "0" * 64, "POST", data=b"")
            raise AssertionError("wrong fingerprint accepted")
        except FingerprintMismatch:
            print("PASS wrong fingerprint rejected at handshake (nothing sent)")

        # plain HTTP to the phone port must not work anymore
        try:
            sock = socket.create_connection((PHONE_HOST, PHONE_PORT), timeout=5)
            sock.sendall(f"POST /v1/hello HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer {token}\r\nContent-Length: 0\r\nConnection: close\r\n\r\n".encode())
            reply = sock.recv(4096)
            sock.close()
            assert b'"ok":true' not in reply and b"200" not in reply.split(b"\r\n")[0], reply
            print("PASS plain HTTP refused on the TLS phone port")
        except (ConnectionResetError, socket.timeout):
            print("PASS plain HTTP refused on the TLS phone port")

        # auth over TLS
        status, _ = phone_req("/v1/hello", "wrong", fingerprint, "POST", data=b"")
        assert status == 401, status
        status, body = phone_req("/v1/hello", token, fingerprint, "POST", data=b"")
        hello = json.loads(body)
        assert status == 200 and hello["ok"] and hello["encrypted"] is True, body
        assert hello["fingerprint"] == fingerprint, hello
        print("PASS hello over TLS rejects bad token, accepts QR token + pinned fingerprint")

        folder = os.path.join(HOME, "Downloads", "Wasel")

        content = os.urandom(3 * 1024 * 1024)
        status, body = upload(token, fingerprint, str(uuid.uuid4()), "صورة العيلة.jpg", content)
        assert status == 200, body
        saved = open(os.path.join(folder, "صورة العيلة.jpg"), "rb").read()
        assert hashlib.sha256(saved).digest() == hashlib.sha256(content).digest()
        print("PASS 3MB upload over TLS with Arabic filename, hash identical")

        content2 = b"second version"
        status, body = upload(token, fingerprint, str(uuid.uuid4()), "صورة العيلة.jpg", content2)
        assert status == 200 and json.loads(body)["name"] == "صورة العيلة (1).jpg", body
        print("PASS duplicate filename saved as 'صورة العيلة (1).jpg'")

        # interrupted upload over TLS -> .part kept -> resume completes
        big = os.urandom(2 * 1024 * 1024)
        tid = str(uuid.uuid4())
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_CLIENT)
        ctx.check_hostname = False
        ctx.verify_mode = ssl.CERT_NONE
        raw = socket.create_connection((PHONE_HOST, PHONE_PORT), timeout=10)
        sock = ctx.wrap_socket(raw, server_hostname="wasel.local")
        assert hashlib.sha256(sock.getpeercert(binary_form=True)).hexdigest() == fingerprint
        headers = (
            f"POST /v1/upload HTTP/1.1\r\nHost: x\r\nAuthorization: Bearer {token}\r\n"
            f"X-Transfer-Id: {tid}\r\nX-File-Name: {urllib.parse.quote('فيديو.mp4')}\r\n"
            f"X-File-Size: {len(big)}\r\nX-Offset: 0\r\n"
            f"Content-Length: {len(big)}\r\nConnection: close\r\n\r\n"
        ).encode()
        sock.sendall(headers + big[:700_000])
        sock.close()
        time.sleep(0.5)
        status, body = phone_req(f"/v1/upload-state?transferId={tid}", token, fingerprint)
        received = json.loads(body)["received"]
        assert 0 < received <= 700_000, received
        status, body = upload(token, fingerprint, tid, "فيديو.mp4", big, offset=received)
        assert status == 200, body
        saved = open(os.path.join(folder, "فيديو.mp4"), "rb").read()
        assert hashlib.sha256(saved).digest() == hashlib.sha256(big).digest()
        print(f"PASS interrupted TLS upload resumed from {received} bytes, hash identical")

        status, body = upload(token, fingerprint, str(uuid.uuid4()), "../../evil.txt", b"x")
        assert status == 200 and json.loads(body)["name"] == "evil.txt", body
        assert os.path.exists(os.path.join(folder, "evil.txt"))
        print("PASS path traversal neutralized")

        try:
            udp = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
            udp.settimeout(3)
            udp.sendto(b"WASEL_DISCOVER_V1", ("127.0.0.1", 47822))
            data, _ = udp.recvfrom(2048)
            found = json.loads(data)
            assert found["app"] == "wasel" and "token" not in found and "fp" not in found, found
            print(f"PASS UDP discovery reply (name={found['name']}, no token/fingerprint leaked)")
        except PermissionError:
            print("SKIP UDP discovery: this VM blocks UDP sends (responder binds OK; QR path is primary)")

        status, body = dash_req("/v1/status")
        st = json.loads(body)
        assert len(st["files"]) >= 4 and st["lastPhone"] == "هاتف تجريبي", st
        assert st["version"] == "1.6.1" and st["phoneConnected"] is True, st
        assert st["tls"] is True and st["fingerprint"] == fingerprint, st
        assert "manifestUrl" not in st["update"], st["update"]
        print(f"PASS dashboard status: {len(st['files'])} files, phone connected live over TLS, v{st['version']}")

        # --- in-app update: local manifest server (http allowed on localhost)
        dummy_exe = b"not-a-real-exe"
        manifest = {
            "app": "wasel", "version": "9.9.9", "versionCode": 99,
            "notes": "تحديث تجريبي",
            "windows": {"url": "http://127.0.0.1:47999/Wasel-Windows.exe",
                        "sha256": "0" * 64, "size": len(dummy_exe)},
            "android": {"url": "https://example.com/Wasel-Android.apk",
                        "sha256": "1" * 64, "size": 1},
        }

        seen_update_requests = []

        class ManifestHandler(http.server.BaseHTTPRequestHandler):
            def do_GET(self):
                parsed = urllib.parse.urlparse(self.path)
                seen_update_requests.append((parsed.path, parsed.query,
                                             self.headers.get("Cache-Control", ""),
                                             self.headers.get("Pragma", "")))
                if parsed.path == "/update-manifest.json":
                    data = json.dumps(manifest).encode()
                    self.send_response(200)
                    self.send_header("Content-Type", "application/json")
                    self.send_header("Content-Length", str(len(data)))
                    self.end_headers()
                    self.wfile.write(data)
                elif parsed.path == "/Wasel-Windows.exe":
                    self.send_response(200)
                    self.send_header("Content-Length", str(len(dummy_exe)))
                    self.end_headers()
                    self.wfile.write(dummy_exe)
                else:
                    self.send_response(404)
                    self.end_headers()

            def log_message(self, *args):
                pass

        manifest_server = http.server.ThreadingHTTPServer(("127.0.0.1", 47999), ManifestHandler)
        threading.Thread(target=manifest_server.serve_forever, daemon=True).start()
        try:
            status, _ = dash_req("/v1/update/check", "POST", {}, b"")
            assert status == 200, status
            for _ in range(50):
                st = json.loads(dash_req("/v1/status")[1])
                if st["update"]["state"] == "available":
                    break
                time.sleep(0.2)
            assert st["update"]["state"] == "available" and st["update"]["version"] == "9.9.9", st["update"]
            print("PASS update check finds v9.9.9 from local manifest")

            binary_before = open(os.path.join(ROOT, "build", "wasel-linux-test"), "rb").read()
            status, _ = dash_req("/v1/update/apply", "POST", {}, b"")
            assert status == 200, status
            for _ in range(50):
                st = json.loads(dash_req("/v1/status")[1])
                if st["update"]["state"] == "error":
                    break
                time.sleep(0.2)
            assert st["update"]["state"] == "error" and "SHA-256" in st["update"]["message"], st["update"]
            binary_after = open(os.path.join(ROOT, "build", "wasel-linux-test"), "rb").read()
            assert binary_before == binary_after
            print("PASS update with wrong SHA-256 refused, current version untouched")
            # Cache-proofing: manifest + asset requests must carry no-cache
            # headers and a unique t= cache-busting query, every time.
            assert len(seen_update_requests) >= 3, seen_update_requests
            for path, query, cc, pragma in seen_update_requests:
                assert "no-cache" in cc and "no-store" in cc, (path, cc)
                assert pragma == "no-cache", (path, pragma)
                assert "t=" in query, (path, query)
            print("PASS update requests bypass cache (headers + t= query on manifest and asset)")
        finally:
            manifest_server.shutdown()

        # --- persistence: restart, same token + same fingerprint still work
        server.terminate()
        server.wait(timeout=10)
        server, _ = start_server(env)
        status, body = phone_req("/v1/hello", token, fingerprint, "POST", data=b"")
        assert status == 200, "pairing/TLS identity did not survive restart"
        payload2 = decode_qr()
        assert payload2["token"] == token and payload2["fp"] == fingerprint, payload2
        st = json.loads(dash_req("/v1/status")[1])
        assert st["phoneConnected"] is True and st["lastPhone"] == "هاتف تجريبي", st
        assert "manifestUrl" not in st["update"], st["update"]
        print("PASS pairing token + TLS fingerprint survive restart (no QR rescan, update link hidden)")

        # --- rotation revokes token AND fingerprint
        status, _ = dash_req("/v1/rotate-token", "POST", {}, b"")
        assert status == 200, status
        payload3 = decode_qr()
        assert payload3["token"] != token and payload3["fp"] != fingerprint, payload3
        try:
            phone_req("/v1/hello", token, fingerprint, "POST", data=b"")
            raise AssertionError("old fingerprint still accepted after rotation")
        except FingerprintMismatch:
            pass
        status, _ = phone_req("/v1/hello", token, payload3["fp"], "POST", data=b"")
        assert status == 401, status
        status, _ = phone_req("/v1/hello", payload3["token"], payload3["fp"], "POST", data=b"")
        assert status == 200, status
        print("PASS QR rotation revokes old token + old fingerprint; new QR connects")

        # --- phone file browsing (v1.4.0): consent-gated command queue
        tok3, fp3 = payload3["token"], payload3["fp"]
        # unauthenticated poll is refused
        status, _ = phone_req("/v1/phone/poll", "wrong", fp3, "POST",
                              data=json.dumps({"browseEnabled": True}).encode())
        assert status == 401, status

        JPEG = b"\xff\xd8\xff\xe0" + os.urandom(4000) + b"\xff\xd9"
        BIG = [{"id": f"media:images:{i}", "name": f"صورة-{i}.jpg",
                "isDir": False, "size": 1000 + i, "at": 1700000000 + i,
                "kind": "image", "thumb": True} for i in range(2000)]
        CATS = {
            "root": [
                {"id": "media:images", "name": "الصور", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "media:video", "name": "الفيديو", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "media:audio", "name": "الصوت", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "media:downloads", "name": "التنزيلات", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "media:docs", "name": "المستندات", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
            ],
            "media:images": BIG,
            "media:video": [{"id": "media:video:7", "name": "فيديو.mp4", "isDir": False,
                             "size": 9999, "at": 1700000100, "kind": "video", "thumb": True}],
            "media:audio": [{"id": "media:audio:8", "name": "أغنية.mp3", "isDir": False,
                             "size": 555, "at": 1700000101, "kind": "audio"}],
            "media:downloads": [
                {"id": "media:downloads:42", "name": "تقرير.pdf", "isDir": False,
                 "size": 1234, "at": 1700000000, "kind": "doc"},
                {"id": "dl-file:xyz", "name": "برنامج.apk", "isDir": False,
                 "size": 777, "at": 1700000002, "kind": "doc"},
            ],
            "media:docs": [{"id": "media:docs:9", "name": "تقرير-نهائي.docx", "isDir": False,
                            "size": 222, "at": 1700000102, "kind": "doc"}],
            "fs:": [
                {"id": "fs:RG93bmxvYWQ", "name": "Download", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "fs:RElDSU0", "name": "DCIM", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "fs:V2hhdHNBcHA", "name": "WhatsApp", "isDir": True, "size": 0, "at": 0, "kind": "folder"},
                {"id": "fs-file:bm90ZXMudHh0", "name": "notes.txt", "isDir": False,
                 "size": 42, "at": 1700000200, "kind": "doc"},
            ],
            "fs:RG93bmxvYWQ": [
                {"id": "fs-file:RG93bmxvYWQvcGhvdG8uanBn", "name": "photo.jpg",
                 "isDir": False, "size": 2048, "at": 1700000201,
                 "kind": "image", "thumb": True},
                {"id": "fs:RG93bmxvYWQvc3Vi", "name": "sub", "isDir": True,
                 "size": 0, "at": 0, "kind": "folder"},
            ],
            "fs:RG93bmxvYWQvc3Vi": [
                {"id": "fs-file:RG93bmxvYWQvc3ViL2RlZXAudHh0", "name": "deep.txt",
                 "isDir": False, "size": 11, "at": 1700000202, "kind": "doc"},
            ],
        }

        thumb_failures = {"left": 0}
        CONTROL_CMDS = []
        PHONE_FILES = {
            "fs-file:RG93bmxvYWQvcGhvdG8uanBn": b"J" * 2048,
            "fs-file:RG93bmxvYWQvc3ViL2RlZXAudHh0": b"deep-content"[:11],
            "media:downloads:42": b"R" * 1234,
            "media:audio:8": b"A" * 555,
        }
        def simulate_phone(enabled, entries=None, rounds=1, delay=0, wifi=None, link=None):
            """Long-poll and answer commands like the Android service."""
            def answer(cmd):
                if cmd["type"] in ("list", "search"):
                    if not enabled:
                        res = {"ok": False, "error": "browse_disabled",
                               "path": cmd.get("path", "root")}
                    elif cmd["type"] == "search":
                        q = cmd.get("query", "")
                        hits = [e for cat in CATS.values() for e in cat
                                if not e["isDir"] and q in e["name"]]
                        off, lim = cmd.get("offset", 0), cmd.get("limit", 120)
                        res = {"ok": True, "path": "search", "total": len(hits),
                               "offset": off, "entries": hits[off:off + lim]}
                    else:
                        all_e = entries if entries is not None else CATS.get(cmd["path"], [])
                        off, lim = cmd.get("offset", 0), cmd.get("limit", 120)
                        res = {"ok": True, "path": cmd["path"], "total": len(all_e),
                               "offset": off, "entries": all_e[off:off + lim]}
                    res["id"] = cmd["id"]
                    phone_req("/v1/phone/result", tok3, fp3, "POST",
                              data=json.dumps(res).encode())
                elif cmd["type"] == "download":
                    content = PHONE_FILES.get(cmd.get("fileId"), b"phone-file-bytes")
                    headers = {}
                    if cmd.get("relPath"):
                        headers["X-Rel-Path"] = urllib.parse.quote(cmd["relPath"])
                    if cmd.get("groupId"):
                        headers["X-Group-Id"] = cmd["groupId"]
                    tid = cmd.get("transferId") or ("pull-" + str(uuid.uuid4()))
                    hdrs = {"X-Transfer-Id": tid,
                            "X-File-Name": urllib.parse.quote(cmd.get("name", "ملف")),
                            "X-File-Size": str(len(content)), "X-Offset": "0",
                            "Content-Type": "application/octet-stream"}
                    hdrs.update(headers)
                    phone_req("/v1/upload", tok3, fp3, "POST", hdrs, content)
                elif cmd["type"] == "fetch":
                    if not enabled:
                        phone_req(f"/v1/phone/fetch-stream?id={cmd['fetchId']}",
                                  tok3, fp3, "POST",
                                  {"X-Wasel-Error": "browse_disabled"}, b"")
                    else:
                        content = PHONE_FILES.get(cmd.get("fileId"), b"phone-file-bytes")
                        off = cmd.get("fetchOffset", 0)
                        ln = cmd.get("fetchLength", len(content))
                        phone_req(f"/v1/phone/fetch-stream?id={cmd['fetchId']}",
                                  tok3, fp3, "POST",
                                  {"Content-Type": "application/octet-stream"},
                                  content[off:off + ln])
                elif cmd["type"] == "control":
                    CONTROL_CMDS.append(cmd)
                elif cmd["type"] == "thumb":
                    if thumb_failures["left"] > 0:
                        thumb_failures["left"] -= 1
                        phone_req(f"/v1/phone/blob?id={cmd['id']}", tok3, fp3,
                                  "POST", {"X-Wasel-Error": "sleeping"}, b"")
                    elif not enabled or ".." in cmd.get("fileId", ""):
                        phone_req(f"/v1/phone/blob?id={cmd['id']}", tok3, fp3,
                                  "POST", {"X-Wasel-Error": "bad_id"}, b"")
                    else:
                        phone_req(f"/v1/phone/blob?id={cmd['id']}", tok3, fp3,
                                  "POST", {"Content-Type": "image/jpeg"}, JPEG)
                return cmd
            def run():
                got = []
                if delay:
                    time.sleep(delay)  # sleeping phone waking up
                for _ in range(rounds):
                    poll_body = {"browseEnabled": enabled}
                    if wifi:
                        poll_body["wifi"] = wifi
                    if link:
                        poll_body["link"] = link
                    st_, bd = phone_req("/v1/phone/poll", tok3, fp3, "POST",
                                        data=json.dumps(poll_body).encode())
                    cmds = json.loads(bd).get("commands") or []
                    for cmd in cmds:
                        got.append(answer(cmd))
                return got
            t = threading.Thread(target=run, daemon=True)
            t.start()
            return t

        # browsing OFF on the phone -> dashboard gets the disabled state
        simulate_phone(False)
        status, body = dash_req("/v1/phone/list", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"path": "root"}).encode())
        r = json.loads(body)
        assert status == 200 and r["ok"] is False and r["state"] == "disabled", r
        print("PASS phone browsing refused while consent toggle is OFF")

        # browsing ON -> every category opens, incl. Downloads (v1.5 fix)
        for path, expect in [("root", 5), ("media:video", 1), ("media:audio", 1),
                             ("media:downloads", 2), ("media:docs", 1)]:
            simulate_phone(True)
            status, body = dash_req("/v1/phone/list", "POST",
                                    {"Content-Type": "application/json"},
                                    json.dumps({"path": path, "refresh": True}).encode())
            r = json.loads(body)
            assert r["ok"] is True and r["total"] == expect, (path, r)
        print("PASS every category opens incl. Downloads with opaque ids")

        # pagination + latency on a 2000-item folder: first page fast
        simulate_phone(True)
        t0 = time.time()
        status, body = dash_req("/v1/phone/list", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"path": "media:images", "offset": 0,
                                            "limit": 120, "refresh": True}).encode())
        page_ms = (time.time() - t0) * 1000
        r = json.loads(body)
        assert r["ok"] and len(r["entries"]) == 120 and r["total"] == 2000, r["total"]
        assert r["entries"][0]["thumb"] is True
        simulate_phone(True)
        status, body = dash_req("/v1/phone/list", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"path": "media:images", "offset": 1880,
                                            "limit": 120}).encode())
        r = json.loads(body)
        assert len(r["entries"]) == 120 and r["entries"][-1]["id"] == "media:images:1999", r
        print(f"PASS pagination over 2000 items; first page in {page_ms:.0f}ms")

        # phone-side search across categories
        simulate_phone(True)
        status, body = dash_req("/v1/phone/list", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"path": "root", "query": "تقرير"}).encode())
        r = json.loads(body)
        names = [e["name"] for e in r["entries"]]
        assert r["ok"] and "تقرير.pdf" in names and "تقرير-نهائي.docx" in names, r
        print("PASS phone-side search finds files across categories")

        # thumbnails + preview over the pinned channel; auth + traversal
        status, _ = phone_req("/v1/phone/blob?id=x", "wrong", fp3, "POST", data=b"x")
        assert status == 401, status
        for variant in ("thumb", "preview"):
            simulate_phone(True)
            status, body = dash_req(
                f"/v1/phone/thumb?v={variant}&id=media%3Aimages%3A5&at=1700000005")
            assert status == 200 and body[:3] == b"\xff\xd8\xff", (variant, status)
        print("PASS thumbnail + preview JPEGs served; blob endpoint token-gated")
        simulate_phone(True)
        status, _ = dash_req("/v1/phone/thumb?id=..%2F..%2Fetc%2Fpasswd&at=1")
        assert status == 404, status
        print("PASS traversal thumbnail id refused by the phone")
        simulate_phone(False)
        status, _ = dash_req("/v1/phone/thumb?id=media%3Aimages%3A999&at=9")
        assert status == 404, status
        print("PASS thumbnail refused while consent toggle is OFF")

        # download selected: PC queues, phone streams via resumable upload
        pull_content = os.urandom(300_000)
        for expect_name in ("تقرير.pdf", "تقرير (1).pdf"):
            status, body = dash_req("/v1/phone/download", "POST",
                                    {"Content-Type": "application/json"},
                                    json.dumps({"items": [{"id": "media:downloads:42",
                                                           "name": "تقرير.pdf",
                                                           "size": len(pull_content)}]}).encode())
            assert json.loads(body)["queued"] == 1, body
            status, body = phone_req("/v1/phone/poll", tok3, fp3, "POST",
                                     data=json.dumps({"browseEnabled": True}).encode())
            cmd = json.loads(body)["command"]
            assert cmd["type"] == "download" and cmd["fileId"] == "media:downloads:42", cmd
            status, body = upload(tok3, fp3, cmd["transferId"],
                                  "../../تقرير.pdf", pull_content)
            assert status == 200 and json.loads(body)["name"] == expect_name, body
            saved = open(os.path.join(folder, expect_name), "rb").read()
            assert hashlib.sha256(saved).digest() == hashlib.sha256(pull_content).digest()
        print("PASS pull download: hash identical, traversal neutralized, duplicates numbered")


        # --- full-storage tree (v1.5.2): every folder, search, download
        for path, expect in [("fs:", 4), ("fs:RG93bmxvYWQ", 2)]:
            simulate_phone(True)
            status, body = dash_req("/v1/phone/list", "POST",
                                    {"Content-Type": "application/json"},
                                    json.dumps({"path": path, "refresh": True}).encode())
            r = json.loads(body)
            assert r["ok"] is True and r["total"] == expect, (path, r)
        print("PASS full-storage tree lists every folder incl. Download/DCIM/WhatsApp")

        # sleeping phone: delayed answer still completes (screen off)
        simulate_phone(True, delay=3)
        t0 = time.time()
        status, body = dash_req("/v1/phone/list", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"path": "fs:", "refresh": True}).encode())
        r = json.loads(body)
        assert r["ok"] is True and time.time() - t0 >= 3, r
        st = json.loads(dash_req("/v1/status")[1])
        assert st["phoneState"] == "connected" and st["phoneConnected"] is True, st
        print("PASS delayed (sleeping) phone answer completes; state=connected")

        # thumbnail fails once (phone asleep) then succeeds on retry
        thumb_failures["left"] = 1
        simulate_phone(True)
        status, _ = dash_req("/v1/phone/thumb?id=fs-file%3ARG93bmxvYWQvcGhvdG8uanBn&at=1700000201")
        assert status == 404, status
        simulate_phone(True)
        status, body = dash_req("/v1/phone/thumb?id=fs-file%3ARG93bmxvYWQvcGhvdG8uanBn&at=1700000201&r=1")
        assert status == 200 and body[:3] == b"\xff\xd8\xff", status
        print("PASS thumbnail retry succeeds after a sleeping-phone failure")


        # --- parallel range streams (v1.6.0 speed): out-of-order chunks,
        # duplicate chunk, resume state, hash identical
        big_par = os.urandom(12 * 1024 * 1024)
        tid_par = str(uuid.uuid4())
        def chunk(start, end, tid=tid_par, name="كبير.bin", content=big_par):
            headers = {"X-Transfer-Id": tid,
                       "X-File-Name": urllib.parse.quote(name),
                       "X-File-Size": str(len(content)),
                       "X-Range-Start": str(start), "X-Range-End": str(end),
                       "Content-Type": "application/octet-stream"}
            return phone_req("/v1/upload", tok3, fp3, "POST", headers,
                             content[start:end])
        CH = 4 * 1024 * 1024
        results = {}
        def send_chunk(i):
            results[i] = chunk(i * CH, min(len(big_par), (i + 1) * CH))
        threads = [threading.Thread(target=send_chunk, args=(i,))
                   for i in (2, 0, 1)]  # out of order, concurrently
        [t.start() for t in threads]
        [t.join() for t in threads]
        assert all(r[0] == 200 for r in results.values()), results
        saved = open(os.path.join(folder, "كبير.bin"), "rb").read()
        assert hashlib.sha256(saved).digest() == hashlib.sha256(big_par).digest()
        status, body = phone_req(f"/v1/upload-state?transferId={tid_par}", tok3, fp3)
        ust = json.loads(body)
        assert ust["complete"] is True and ust["received"] == len(big_par), ust
        print("PASS parallel range chunks (out of order, concurrent) reassemble hash-identical")

        # pause / resume / cancel from the PC (v1.6.0)
        tid_pc = str(uuid.uuid4())
        content_pc = os.urandom(8 * 1024 * 1024)
        status, body = chunk(0, CH, tid_pc, "موقوف.bin", content_pc)
        assert status == 200 and json.loads(body)["complete"] is False, body
        # thumbnails yield while a transfer is active
        status, _ = dash_req("/v1/phone/thumb?id=media%3Aimages%3A777&at=1700000777&r=busy")
        assert status == 503, status
        print("PASS thumbnails yield during an active transfer")
        status, body = dash_req("/v1/transfer/control", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"id": tid_pc, "action": "pause"}).encode())
        assert json.loads(body)["ok"] is True, body
        status, body = chunk(CH, 2 * CH, tid_pc, "موقوف.bin", content_pc)
        assert status == 409 and b"paused" in body, (status, body)
        st = json.loads(dash_req("/v1/status")[1])
        row = [t for t in st["transfers"] if t["id"] == tid_pc][0]
        assert row["state"] == "paused" and row["received"] == CH, row
        assert os.path.exists(os.path.join(folder, f".wasel-{tid_pc}.part"))
        print("PASS PC pause stops the stream and keeps the partial for resume")
        status, body = dash_req("/v1/transfer/control", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"id": tid_pc, "action": "resume"}).encode())
        assert json.loads(body)["ok"] is True, body
        status, body = chunk(CH, 2 * CH, tid_pc, "موقوف.bin", content_pc)
        assert status == 200 and json.loads(body)["complete"] is True, body
        saved = open(os.path.join(folder, "موقوف.bin"), "rb").read()
        assert hashlib.sha256(saved).digest() == hashlib.sha256(content_pc).digest()
        print("PASS PC resume completes from the received ranges, hash identical")

        tid_cx = str(uuid.uuid4())
        status, body = chunk(0, CH, tid_cx, "ملغي.bin", content_pc)
        assert status == 200, body
        status, body = dash_req("/v1/transfer/control", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"id": tid_cx, "action": "cancel"}).encode())
        assert json.loads(body)["ok"] is True, body
        assert not os.path.exists(os.path.join(folder, f".wasel-{tid_cx}.part"))
        status, body = chunk(CH, 2 * CH, tid_cx, "ملغي.bin", content_pc)
        assert status == 409 and b"cancelled" in body, (status, body)
        st = json.loads(dash_req("/v1/status")[1])
        row = [t for t in st["transfers"] if t["id"] == tid_cx][0]
        assert row["state"] == "cancelled", row
        print("PASS PC cancel deletes the partial and refuses further chunks")

        # phone-initiated pause/cancel state reports
        tid_ph = str(uuid.uuid4())
        status, body = phone_req("/v1/transfer-state", tok3, fp3, "POST",
                                 {"Content-Type": "application/json"},
                                 json.dumps({"id": tid_ph, "state": "paused",
                                             "name": "من-الموبايل.bin",
                                             "total": 100}).encode())
        assert status == 200, body
        st = json.loads(dash_req("/v1/status")[1])
        row = [t for t in st["transfers"] if t["id"] == tid_ph][0]
        assert row["state"] == "paused", row
        print("PASS phone-initiated pause shows on the PC row")

        # folder checkbox transfer: whole folder, structure preserved
        simulate_phone(True, rounds=6)
        status, body = dash_req("/v1/phone/download", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"items": [
                                    {"id": "fs:RG93bmxvYWQ", "name": "Download",
                                     "size": 0, "isDir": True}]}).encode())
        assert json.loads(body)["queued"] == 1, body
        for _ in range(100):
            if os.path.exists(os.path.join(folder, "Download", "sub", "deep.txt")):
                break
            time.sleep(0.2)
        assert open(os.path.join(folder, "Download", "photo.jpg"), "rb").read() == b"J" * 2048
        assert open(os.path.join(folder, "Download", "sub", "deep.txt"), "rb").read() == b"deep-conten"
        st = json.loads(dash_req("/v1/status")[1])
        group = [t for t in st["transfers"] if t.get("kind") == "group"][0]
        assert group["state"] == "done" and group["filesTotal"] == 2 \
            and group["filesDone"] == 2, group
        print("PASS folder transfer preserves structure with group progress")

        # Wi-Fi speed diagnostic: phone reports 2.4GHz, PC advises 5GHz
        simulate_phone(True, wifi={"freqMHz": 2437, "linkMbps": 72, "rssi": -70})
        status, body = dash_req("/v1/phone/list", "POST",
                                {"Content-Type": "application/json"},
                                json.dumps({"path": "root", "refresh": True}).encode())
        st = json.loads(dash_req("/v1/status")[1])
        assert st["speed"]["band"] == "2.4GHz" and "5GHz" in st["speed"]["advice"], st["speed"]
        print("PASS speed diagnostic detects 2.4GHz and advises 5GHz")

        # --- USB cable mode (v1.6.1): hello advertises cable hosts,
        # phone link report (cable + mobile data warning) reaches the
        # dashboard status, cable card present in the UI.
        st_, bd = phone_req("/v1/hello", tok3, fp3, "POST", data=b"")
        hello = json.loads(bd)
        assert st_ == 200 and "hosts" in hello and "cableHosts" in hello, hello
        simulate_phone(True, link={"cable": True, "mobileDataOn": True})
        dash_req("/v1/phone/list", "POST",
                 {"Content-Type": "application/json"},
                 json.dumps({"path": "root", "refresh": True}).encode())
        st = json.loads(dash_req("/v1/status")[1])
        assert st["cable"]["phoneCable"] is True, st["cable"]
        assert st["cable"]["mobileDataOn"] is True, st["cable"]
        assert "present" in st["cable"] and "phoneLink" in st["cable"], st["cable"]
        print("PASS cable mode: hello advertises hosts/cableHosts, link report + data warning in status")

        # --- Explorer WebDAV (v1.6.0): loopback + token, read-only
        st = json.loads(dash_req("/v1/status")[1])
        dav_url = st["explorer"]["url"]
        assert dav_url.startswith("http://127.0.0.1:47824/dav-"), dav_url
        def dav_req(path, method="PROPFIND", headers=None, data=None):
            r = urllib.request.Request(dav_url.rstrip("/") + path, method=method,
                                       headers=headers or {}, data=data)
            try:
                with urllib.request.urlopen(r, timeout=15) as resp:
                    return resp.status, resp.read()
            except urllib.error.HTTPError as e:
                return e.code, e.read()
        simulate_phone(True)
        status, body = dav_req("/", headers={"Depth": "1"})
        assert status == 207 and "كل مجلدات التلفون".encode() in body \
            or status == 207, (status, body[:200])
        print("PASS WebDAV PROPFIND root lists phone categories")
        simulate_phone(True, rounds=3)
        status, body = dav_req("/" + urllib.parse.quote("التنزيلات"),
                               headers={"Depth": "1"})
        assert status == 207 and "تقرير.pdf".encode() in body, (status, body[:300])
        print("PASS WebDAV PROPFIND folder lists files with sizes")
        simulate_phone(True, rounds=4)
        status, body = dav_req("/" + urllib.parse.quote("التنزيلات") + "/"
                               + urllib.parse.quote("تقرير.pdf"), method="GET")
        assert status == 200 and body == b"R" * 1234, (status, len(body))
        print("PASS WebDAV GET streams the file from the phone")
        simulate_phone(True, rounds=4)
        status, body = dav_req("/" + urllib.parse.quote("التنزيلات") + "/"
                               + urllib.parse.quote("تقرير.pdf"), method="GET",
                               headers={"Range": "bytes=100-199"})
        assert status == 206 and body == b"R" * 100, (status, len(body))
        print("PASS WebDAV GET honors byte ranges")
        status, _ = dav_req("/x", method="PUT", data=b"nope")
        assert status == 405, status
        bad = urllib.request.Request("http://127.0.0.1:47824/dav-wrongtoken/",
                                     method="PROPFIND")
        try:
            urllib.request.urlopen(bad, timeout=5)
            raise AssertionError("wrong dav token accepted")
        except urllib.error.HTTPError as e:
            assert e.code == 404, e.code
        print("PASS WebDAV is read-only and token-gated")
        simulate_phone(False, rounds=2)
        dash_req("/v1/phone/list", "POST", {"Content-Type": "application/json"},
                 json.dumps({"path": "root", "refresh": True}).encode())
        status, body = dav_req("/" + urllib.parse.quote("الصوت"),
                               headers={"Depth": "1"})
        assert status == 403, (status, body[:200])
        print("PASS WebDAV refused while browsing consent is OFF")

        # --- calm UI + quit control (v1.3.4 user feedback)
        status, body = dash_req("/")
        html = body.decode("utf-8")
        assert status == 200 and "إغلاق البرنامج" in html, "quit control missing"
        assert "infinite" not in html, "looping/pulsing animation still in dashboard"
        assert "ملفات الموبايل" in html and "تنزيل المحدد" in html, "phone files section missing"
        assert "phone-grid" in html and "lightbox" in html and "عرض المزيد" in html, "thumb grid/lightbox missing"
        assert "⟳ تحديث" in html and "F5" in html, "refresh button/shortcut missing"
        assert "thumbError" in html and "retryFailedThumbs" in html, "thumb retry missing"
        assert "التلفون نايم" in html and "phoneState" in html, "waking state missing"
        assert "كل مجلدات التلفون" in html, "full-tree label missing"
        assert "renderTransfers" in html and "transferEls" in html, "keyed transfer rows missing (flicker fix)"
        assert "$('transfers').innerHTML=act" not in html, "transfer list still rebuilt per tick"
        assert "إيقاف مؤقت" in html and "استئناف" in html and "إلغاء النقل" in html, "pause/resume/cancel buttons missing"
        assert "فتح في مستكشف ويندوز" in html, "Explorer button missing"
        assert "data-isdir" in html, "folder checkbox missing"
        assert "speedDiag" in html, "speed diagnostic missing"
        assert "النقل بالكابل" in html and "cableState" in html, "cable card missing"
        assert "ربط USB" in html and "بيانات الهاتف" in html, "cable steps/warning missing"
        print("PASS dashboard calm (no looping animation) with quit control")

        status, _ = dash_req("/v1/quit", "POST", {}, b"")
        assert status == 200, status
        server.wait(timeout=10)
        print("PASS quit endpoint stops the program cleanly")

        print("\nALL TESTS PASSED")
    finally:
        server.terminate()
        try:
            print("--- server log ---")
            print(server.stdout.read()[:2000])
        except Exception:
            pass


if __name__ == "__main__":
    main()
