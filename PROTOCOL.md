# Wasel Protocol v2 — بروتوكول «واصل» (TLS pinned via QR)

Local-first file transfer between Android and Windows. No cloud, no account,
no internet route is used for file data: everything stays on the LAN. This is enforced, not just intended: the
Android client refuses any host that is not private/link-local
(10/8, 172.16/12, 192.168/16, 169.254/16, loopback) at pairing parse,
discovery adoption and connection open, before any socket; the PC only
ever advertises private LAN addresses in QR/discovery
(same Wi-Fi, or the phone's hotspot with mobile data off).

## Roles

- **Windows app** = receiver + pairing host. Single Go binary, embedded
  Arabic RTL dashboard served on loopback only, QR shown on screen.
- **Android app** = sender. Scans the QR once, then: choose files → Send.

## Pairing payload (QR code)

The QR encodes JSON (UTF-8):

```json
{
  "v": 2,
  "app": "wasel",
  "name": "DESKTOP-XXXX",
  "port": 47821,
  "hosts": ["192.168.1.10", "192.168.43.2"],
  "token": "<32 hex chars, persistent across restarts/updates>",
  "issuedAt": 1735689600,
  "tls": true,
  "fp": "<SHA-256 fingerprint of the PC TLS certificate, hex>"
}
```

- `hosts` lists every private IPv4 of the PC; the phone tries each in order
  (covers Wi-Fi and hotspot subnets).
- `token` is a 128-bit random secret generated on first run and persisted
  in the Windows app settings (`%AppData%\Wasel\settings.json`), so it
  survives restarts and self-updates. It is rotatable from the dashboard
  ("رمز QR جديد"), which invalidates the old pairing immediately. It is
  required for every LAN endpoint; anyone who cannot see the PC screen
  cannot pair.
- `fp` is the SHA-256 fingerprint of the PC's self-signed TLS certificate
  (ECDSA P-256, generated once and persisted with the settings in
  `%AppData%\Wasel\tls-cert.pem` / `tls-key.pem`, key owner-only). The
  phone pins it in the TLS handshake: a different certificate is refused
  before the token or any file bytes are sent, with a clear Arabic
  "fingerprint mismatch — rescan" state. The private key never leaves
  the PC and is never in the QR code.
- After a successful scan the phone stores the pairing; next time it just
  reconnects — no rescan. Rotating the QR code from the dashboard
  regenerates BOTH token and certificate, revoking the old pairing
  completely; the phone then asks for a fresh scan.
- Migration from v1.1: a stored v1 pairing has no fingerprint, so the
  updated phone app guides the user through ONE fresh QR scan (after the
  Windows app is also on 1.2) instead of falling back to plain HTTP.
  There is no plain-HTTP mode for phone traffic in v1.2.

## Endpoints (HTTPS/TLS 1.2+ on the LAN port 47821, token = `Authorization: Bearer <token>`; dashboard HTTP on loopback 127.0.0.1:47823 only)

| Method | Path | Auth | Purpose |
|---|---|---|---|
| POST | `/v1/hello` | token | Verify pairing; returns PC name/version |
| GET | `/v1/upload-state?transferId=…` | token | Bytes already received (resume) |
| POST | `/v1/upload` | token | Stream one file (raw body) |
| GET | `/` , `/v1/status`, `/qr.png` | loopback only | Windows dashboard |
| POST | `/v1/update/settings` · `/v1/update/check` · `/v1/update/apply` | loopback only | Windows in-app update |

Upload headers: `X-Transfer-Id` (UUID per file), `X-File-Name`
(URL-encoded UTF-8), `X-Device-Name` (URL-encoded), `X-Offset` (resume
offset, default 0), `Content-Length` = remaining bytes.

Receiver behavior:
- Streams to `<transferId>.part` in the receive folder, never buffering the
  whole file in RAM; verifies final size, then atomically renames.
- Duplicate names become `name (1).ext`, `name (2).ext`, …
- Interrupted transfer keeps the `.part`; retrying the same transfer resumes
  from the received byte count instead of starting over.
- Path traversal is impossible: only the base name is kept.

## Live connection status & auto-reconnect

- The phone sends `POST /v1/hello` as a heartbeat on launch, on resume,
  and every ~8 seconds while open (paused during transfers). The Windows
  dashboard considers the phone connected when the last hello/upload was
  < 25 s ago and shows the phone name; the phone shows the PC name and a
  clear connected/disconnected state, and the Send button reflects it.
- If hello fails, the phone falls back to UDP discovery (throttled) to
  learn the PC's new IP/port, then retries hello with the stored token.
  Reopening the Windows app or returning to the same network therefore
  reconnects automatically without rescanning the QR code.
- A `401` means the token was rotated on the PC; the phone shows a clear
  "scan the new QR" state instead of a generic disconnect.

## Phone file browsing (v1.4.0, faster in v1.5.0)

Consent-gated on the phone («السماح للكمبيوتر بتصفح ملفاتي», OFF by
default, revocable instantly). The phone stays the client, running a
foreground connection service («إبقاء الاتصال», dataSync type) so the
session survives screen-off: the PC queues commands, the phone
long-polls `POST /v1/phone/poll` (token + pinned TLS, up to 20 s hold,
batches of up to 24 commands), answers list/search pages via
`POST /v1/phone/result`, thumbnail/preview JPEGs via
`POST /v1/phone/blob?id=…`, and streams chosen files through the
normal resumable `POST /v1/upload`. Dashboard side (loopback only):
`POST /v1/phone/list` (path + offset/limit pagination, or query for
phone-side search across categories), `GET /v1/phone/thumb?id=&v=`,
`POST /v1/phone/download`. Listings cover MediaStore
photos/videos/audio/documents, a merged Downloads view (Downloads
collection + Files by relative path + optional user-granted Download
folder tree, since Android 13+ hides other apps' downloads), plus one
optional SAF folder tree. Entries carry opaque ids
(`media:images:123`, `saf:<base64 docId>`, `dl-file:<base64 docId>`),
never filesystem paths, so traversal is impossible by construction.
With consent OFF the phone refuses every command (`browse_disabled`).


## Parallel ranges, folder transfer, pause/cancel, Explorer (v1.6.0)

- **Parallel range upload**: files ≥8 MiB upload as 4 MiB chunks over
  4 parallel TLS streams (`X-Range-Start`/`X-Range-End` on
  `POST /v1/upload`). The PC preallocates the `.part`, writes each
  chunk at its offset, and tracks merged covered ranges;
  `GET /v1/upload-state` returns `{received, ranges, state, complete}`
  so resume (after pause, doze, or a dropped stream) sends only the
  missing ranges. Chunks are idempotent.
- **Folder transfer**: dashboard download items may be folders; the PC
  expands them recursively (breadth-first, all pages), creates a group
  transfer row (file count/total/progress), and queues one download
  command per file carrying `transferId`, `relPath` and `groupId`.
  The phone echoes `X-Rel-Path`/`X-Group-Id` on upload; the PC
  sanitizes the relative path (no `..`, drive, or illegal characters)
  and recreates the structure under a numbered-once group root.
  Empty folders are created too.
- **Pause/resume/cancel**: dashboard `POST /v1/transfer/control`
  {id, action} sets a control flag checked by upload streams (~200 ms),
  purges queued download commands on cancel, and sends the phone a
  `control` command; resume re-queues pull downloads with the same
  transfer id. The phone reports its own pause/cancel via
  `POST /v1/transfer-state`. Pause keeps the `.part`; cancel deletes
  it. States: active/paused/cancelled/done/failed/preparing.
- **Speed diagnostic**: the phone reports Wi-Fi frequency/link speed/
  RSSI in the poll body; the dashboard status exposes `speed`
  {band, linkMbps, rssi, lastSpeedBps, advice} with plain Arabic
  guidance (2.4 GHz ceiling vs 5 GHz). Thumbnails yield (503 / phone
  `busy_transfer`) while a transfer is actively progressing.
- **Explorer WebDAV**: read-only WebDAV on 127.0.0.1:47824 under
  `/dav-<random-token>/` (OPTIONS/PROPFIND/GET/HEAD, byte ranges).
  Listings resolve by display name inside the virtual tree; file reads
  queue a `fetch` command and the phone streams the range back via
  `POST /v1/phone/fetch-stream?id=…`, relayed without whole-file
  buffering. Loopback bind + token path + phone consent gate;
  writes return 405. Windows' redirector default 50 MB file limit
  applies in Explorer; in-app download has no such limit.

## USB cable mode (v1.6.1)

Android USB tethering puts the PC on a RNDIS/NCM adapter, typically
192.168.42.0/24 (phone = gateway .129) — still private LAN, so the
local-only guard covers it unchanged. The PC classifies interfaces
(cable subnet or RNDIS/USB/NCM name), advertises cable addresses
first in the QR payload (`cableHosts`), discovery replies and every
`/v1/hello` response (`hosts` + `cableHosts`). The phone merges
advertised hosts on hello and always tries cable hosts first, so
plugging the cable in switches the session automatically and
unplugging falls back to Wi-Fi; transfers resume from covered
ranges either way. The phone reports `link:{cable,mobileDataOn}`
with each poll; both UIs show «متصل بالكابل ⚡» vs Wi-Fi and warn
when mobile data is on (the PC must never draw on the phone plan —
Wasel itself never routes to the internet). Cable tuning: 8 parallel
range streams × 8 MiB chunks (Wi-Fi: 4 × 4 MiB).

## In-app updates (v1.1+)

Both apps check a small JSON manifest at the embedded stable HTTPS URL
(GitHub Releases `latest` asset; hidden from the user, one update button).
The check runs non-blocking on startup and from a manual button. File
transfer itself never uses the internet — only update checks/downloads do.
Every manifest fetch and asset download bypasses caches: `Cache-Control:
no-cache, no-store, max-age=0` + `Pragma: no-cache` headers and a unique
`t=<unix millis>` cache-busting query parameter, so a newly published
release is seen and downloaded immediately. Stale in-memory results are
discarded before each check.

```json
{
  "app": "wasel",
  "version": "1.5.0",
  "versionCode": 11,
  "notes": "What is new, shown in both apps",
  "publishedAt": "2026-12-26T18:00:00Z",
  "windows": {"url": "https://…/Wasel-Windows.exe", "sha256": "<hex>", "size": 6538752},
  "android": {"url": "https://…/Wasel-Android.apk", "sha256": "<hex>", "size": 307880}
}
```

Rules enforced by both apps:

- Manifest and download URLs must be HTTPS (plain HTTP only for
  `localhost`, for testing); every redirect hop is re-validated.
- Downloaded bytes are hashed while streaming; size (when present) and
  SHA-256 must match the manifest or the update is refused and deleted.
- Windows compares `version`; Android compares `versionCode`.
- Windows: downloads next to the running EXE, renames running EXE to
  `.old`, moves the new one into place (rollback on failure), restarts
  itself on the same port, and cleans up `.old` on next launch. Settings
  and pairing token are preserved.
- Android: downloads the APK to internal storage, verifies it, and opens
  the system installer via a `content://` URI (own `ApkProvider`, no
  AndroidX). Android outside Google Play cannot install silently, so the
  user confirms with one tap (plus a one-time "install unknown apps"
  permission). Data and pairing are preserved; the APK must be signed
  with the same key as the installed app.
- Generate a manifest with `tools/make_manifest.py`. v1.0 had no updater,
  so v1.1 is the last manual install; updates work from v1.1 onward.

## Discovery fallback (no QR / IP changed)

UDP broadcast on port **47822**: phone sends `WASEL_DISCOVER_V1`, PC replies
JSON `{app:"wasel", name, port, hosts, tls:true}` (never the token, never
the fingerprint). Discovery only refreshes the address of an already
paired PC; trust comes from the QR code alone, so a stranger on the same
Wi-Fi cannot redirect the phone to a fake PC or send files to it.

## Security notes

- Dashboard/status/QR endpoints are bound to 127.0.0.1 only (separate
  loopback listener), so the QR code never leaves the PC screen.
- Phone traffic is TLS (1.2+, ECDSA P-256 self-signed certificate) with
  the fingerprint pinned from the QR code — the LocalSend model. A LAN
  attacker can see that encrypted traffic exists, but cannot read it,
  impersonate the PC, or learn the pairing token.
- Token comparison is constant-time; fingerprint comparison is
  constant-time in the Android trust manager.
- The certificate/key and token persist across restarts and self-updates,
  so updating does not force a rescan (except the one-time v1.1 -> v1.2
  migration scan).
