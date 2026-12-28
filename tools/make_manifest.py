#!/usr/bin/env python3
"""Generate update-manifest.json for a Wasel release.

Usage:
  python3 tools/make_manifest.py \
      --version 1.3.0 --version-code 4 \
      --base-url https://github.com/USER/wasel/releases/download/v1.3.0 \
      --notes "إيه الجديد في الإصدار ده" \
      --windows build/Wasel-Windows.exe \
      --android build/Wasel-Android.apk \
      --out update-manifest.json

Upload the EXE, APK and this manifest to the same GitHub release. The
apps already embed the stable latest-manifest URL and fetch it
cache-busted, so the new release is picked up immediately.
"""
import argparse
import hashlib
import json
import os
import sys
from datetime import datetime, timezone


def asset(base_url, path):
    data = open(path, "rb").read()
    return {
        "url": base_url.rstrip("/") + "/" + os.path.basename(path),
        "sha256": hashlib.sha256(data).hexdigest(),
        "size": len(data),
    }


def main():
    ap = argparse.ArgumentParser(description="Generate Wasel update-manifest.json")
    ap.add_argument("--version", required=True, help="e.g. 1.2.0")
    ap.add_argument("--version-code", required=True, type=int, help="Android versionCode, must increase every release")
    ap.add_argument("--base-url", required=True, help="HTTPS folder/release URL containing the EXE and APK")
    ap.add_argument("--notes", default="", help="release notes shown in both apps")
    ap.add_argument("--windows", required=True, help="path to Wasel-Windows.exe")
    ap.add_argument("--android", required=True, help="path to Wasel-Android.apk")
    ap.add_argument("--out", default="update-manifest.json")
    args = ap.parse_args()

    if not args.base_url.startswith("https://"):
        sys.exit("base-url must be https:// (apps refuse plain-http update URLs)")

    manifest = {
        "app": "wasel",
        "version": args.version,
        "versionCode": args.version_code,
        "notes": args.notes,
        "publishedAt": datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%SZ"),
        "windows": asset(args.base_url, args.windows),
        "android": asset(args.base_url, args.android),
    }
    with open(args.out, "w", encoding="utf-8") as f:
        json.dump(manifest, f, ensure_ascii=False, indent=2)
        f.write("\n")
    print(f"wrote {args.out} for v{args.version} (versionCode {args.version_code})")


if __name__ == "__main__":
    main()
