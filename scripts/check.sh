#!/usr/bin/env bash
# SPDX-License-Identifier: LicenseRef-AndroidWrt
# Copyright (C) 2026 AndroidWrt Foundation & Hikaru (i@rua.moe) - https://androidwrt.org
# Keep this notice in copies and derivative works; commercial use requires written permission (LICENSE).
# Verification gate: SPDX headers, Go race tests, android/arm64 vet, frontend + rebornd build, and Lite APK build.
set -euo pipefail
cd "$(dirname "$0")/.."

echo "==> [1/4] Checking SPDX headers"
python3 - <<'PY'
import os, subprocess
skip_ext = {".md", ".json", ".po", ".pot", ".sum", ".svg", ".png", ".ico", ".gitignore"}
skip_names = {"LICENSE", "NOTICE", ".gitignore"}
bad = []
for p in subprocess.check_output(["git", "ls-files"], text=True).splitlines():
    name = os.path.basename(p)
    if name in skip_names or os.path.splitext(p)[1] in skip_ext:
        continue
    if not os.path.isfile(p):
        continue
    with open(p, "r", encoding="utf-8", errors="replace") as fh:
        head = "".join([fh.readline() for _ in range(6)])
    if "SPDX-License-Identifier: LicenseRef-AndroidWrt" not in head:
        bad.append(p)
if bad:
    raise SystemExit("Missing SPDX header:\n" + "\n".join(bad))
PY

echo "==> [2/4] Running Go race tests and android/arm64 vet"
(cd reborn && go test -race ./... && GOOS=android GOARCH=arm64 go vet ./...)

echo "==> [3/4] Building frontend + rebornd"
./build.sh

echo "==> [4/4] Building AndroidWrt Lite APK"
SDK="${ANDROID_HOME:-${ANDROID_SDK_ROOT:-}}"
if [ -z "$SDK" ]; then
  if [ -d "$HOME/Android/Sdk" ]; then
    SDK="$HOME/Android/Sdk"
  elif [ -d "$HOME/Library/Android/sdk" ]; then
    SDK="$HOME/Library/Android/sdk"
  fi
fi
if [ -n "$SDK" ] && [ -f "$SDK/platforms/android-30/android.jar" ] && [ -x "$SDK/build-tools/${BUILD_TOOLS:-35.0.0}/d8" ]; then
  ANDROID_HOME="$SDK" ./android/build.sh
else
  echo "    skip: Android SDK (platforms;android-30 / build-tools;35.0.0) not found"
fi
