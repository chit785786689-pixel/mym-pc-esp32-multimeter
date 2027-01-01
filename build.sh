#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")"
mkdir -p dist releases

echo "==> Running Go tests..."
go test -v ./...

echo "==> Building MYM-PC ESP32-S3 Multimeter v2.0 (JTX A9 Edition) Windows 64-bit portable EXE..."
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w -H windowsgui" \
  -o dist/MYM-PC-ESP32-Multimeter.exe .

echo "==> Building Linux test binary..."
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
  go build -trimpath -ldflags="-s -w" \
  -o dist/mym-pc-esp32-multimeter-linux .

cp dist/MYM-PC-ESP32-Multimeter.exe releases/MYM-PC-ESP32-Multimeter.exe

echo "==> Packaging Windows Portable ZIP (v2.0)..."
python3 - <<'PY'
import zipfile, os, shutil
zip_path = "dist/MYM-PC-ESP32-Multimeter-v2.0-Windows.zip"
with zipfile.ZipFile(zip_path, "w", zipfile.ZIP_DEFLATED) as zf:
    zf.write("dist/MYM-PC-ESP32-Multimeter.exe", "MYM-PC-ESP32-Multimeter/MYM-PC-ESP32-Multimeter.exe")
    zf.write("firmware/esp32s3_multimeter/esp32s3_multimeter.ino", "MYM-PC-ESP32-Multimeter/firmware/esp32s3_multimeter.ino")
    zf.write("README_MY.txt", "MYM-PC-ESP32-Multimeter/README_MY.txt")
shutil.copy2(zip_path, "releases/MYM-PC-ESP32-Multimeter-v2.0-Windows.zip")
print(f"Created {zip_path} ({os.path.getsize(zip_path):,} bytes)")
PY

ls -lh dist/ releases/
