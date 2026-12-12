#!/bin/sh
# Run from app/. MyGo embeds and signs the resulting extension.
set -eu
out=$1
sdk=${2:-iphoneos}
case "$sdk" in
    iphoneos) target=arm64-apple-ios17.0 ;;
    iphonesimulator) target="$(uname -m)-apple-ios17.0-simulator" ;;
    *) exit 2 ;;
esac
mkdir -p "$out"
xcrun --sdk "$sdk" swiftc -sdk "$(xcrun --sdk "$sdk" --show-sdk-path)" \
    -target "$target" -application-extension -parse-as-library -emit-executable \
    -Xlinker -e -Xlinker _NSExtensionMain \
    mobilepush/extension/NotificationService.swift -o "$out/NotificationService"
python3 - "$out" "$sdk" <<'PY'
import json
import plistlib
import sys
from pathlib import Path

config = json.loads(Path("mygo.json").read_text())
sdk = sys.argv[2]
with (Path(sys.argv[1]) / "Info.plist").open("wb") as f:
    plistlib.dump({
        "CFBundleIdentifier": config["identifier"] + ".NotificationService",
        "CFBundleExecutable": "NotificationService",
        "CFBundleName": "NotificationService",
        "CFBundleDisplayName": "Paddock Notification Service",
        "CFBundleInfoDictionaryVersion": "6.0",
        "CFBundlePackageType": "XPC!",
        "CFBundleShortVersionString": config["version"],
        "CFBundleVersion": str(config["ios"].get("buildNumber") or "1"),
        "DTPlatformName": sdk,
        "MinimumOSVersion": config["ios"]["minimumSystemVersion"],
        "UIDeviceFamily": [1, 2],
        "UIRequiredDeviceCapabilities": ["arm64"],
        "NSExtension": {
            "NSExtensionPointIdentifier": "com.apple.usernotifications.service",
            "NSExtensionPrincipalClass": "NotificationService",
        },
    }, f)
PY
