#!/usr/bin/env bash
# Builds Wasel-Android.apk with the official Android SDK command-line tools
# (aapt2 + javac + d8 + zipalign + apksigner). No Gradle/AndroidX needed:
# the app uses only the Android framework + ZXing core for QR decoding.
#
# Required env (defaults point at ../.toolchains used during development):
#   JAVA_HOME, ANDROID_SDK_ROOT, ZXING_JAR
set -euo pipefail
cd "$(dirname "$0")"

TOOLCHAINS="${TOOLCHAINS:-../.toolchains}"
export JAVA_HOME="${JAVA_HOME:-$TOOLCHAINS/jdk}"
export PATH="$JAVA_HOME/bin:$PATH"
ANDROID_SDK_ROOT="${ANDROID_SDK_ROOT:-$TOOLCHAINS/android-sdk}"
ZXING_JAR="${ZXING_JAR:-$TOOLCHAINS/dl/zxing-core.jar}"
BUILD_TOOLS="$ANDROID_SDK_ROOT/build-tools/35.0.0"
ANDROID_JAR="$ANDROID_SDK_ROOT/platforms/android-34/android.jar"
OUT="../build"
WORK="build-work"

rm -rf "$WORK"
mkdir -p "$WORK/gen" "$WORK/classes" "$WORK/dex" "$OUT"

echo "== resources =="
"$BUILD_TOOLS/aapt2" compile --dir res -o "$WORK/res.zip"
"$BUILD_TOOLS/aapt2" link \
  -o "$WORK/unsigned.apk" \
  -I "$ANDROID_JAR" \
  --manifest AndroidManifest.xml \
  --java "$WORK/gen" \
  --min-sdk-version 26 \
  --target-sdk-version 34 \
  --version-code 12 \
  --version-name 1.5.1 \
  "$WORK/res.zip"

echo "== java =="
find src "$WORK/gen" -name '*.java' > "$WORK/sources.txt"
"$JAVA_HOME/bin/javac" -encoding UTF-8 -source 8 -target 8 \
  -cp "$ANDROID_JAR:$ZXING_JAR" \
  -d "$WORK/classes" \
  @"$WORK/sources.txt"

echo "== dex =="
"$JAVA_HOME/bin/jar" cf "$WORK/classes.jar" -C "$WORK/classes" .
"$BUILD_TOOLS/d8" --lib "$ANDROID_JAR" --min-api 26 \
  --output "$WORK/dex" \
  "$WORK/classes.jar" "$ZXING_JAR"

echo "== package =="
cp "$WORK/unsigned.apk" "$WORK/with-dex.apk"
(cd "$WORK/dex" && zip -q ../with-dex.apk classes.dex)
"$BUILD_TOOLS/zipalign" -f 4 "$WORK/with-dex.apk" "$WORK/aligned.apk"

# Test signing key (NOT production signing): generated locally, kept out of
# the deliverables and source archive, password only via environment.
# IMPORTANT: updates only install over the existing app if every release is
# signed with this same key. A Play Store release would use a private key.
KEYSTORE="${WASEL_KEYSTORE:-$TOOLCHAINS/wasel-test.keystore}"
: "${WASEL_KS_PASS:?set WASEL_KS_PASS to the keystore password}"
if [ ! -f "$KEYSTORE" ]; then
  "$JAVA_HOME/bin/keytool" -genkeypair -keystore "$KEYSTORE" \
    -alias wasel-test -keyalg RSA -keysize 2048 -validity 3650 \
    -storepass "$WASEL_KS_PASS" -keypass "$WASEL_KS_PASS" \
    -dname "CN=Wasel Test,O=Wasel,C=EG" >/dev/null
fi
"$BUILD_TOOLS/apksigner" sign \
  --ks "$KEYSTORE" --ks-pass "pass:$WASEL_KS_PASS" --key-pass "pass:$WASEL_KS_PASS" \
  --out "$OUT/Wasel-Android.apk" "$WORK/aligned.apk"

echo "== verify =="
"$BUILD_TOOLS/apksigner" verify --verbose "$OUT/Wasel-Android.apk" > "$WORK/verify.txt"
head -4 "$WORK/verify.txt"
"$BUILD_TOOLS/aapt2" dump badging "$OUT/Wasel-Android.apk" > "$WORK/badging.txt"
head -2 "$WORK/badging.txt"
grep -E "REQUEST_INSTALL_PACKAGES|apkprovider" "$WORK/badging.txt" || true
ls -lh "$OUT/Wasel-Android.apk"
echo "APK_BUILD_OK"
