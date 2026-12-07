#!/usr/bin/env bash
set -euo pipefail

repo=$(cd "$(dirname "$0")/../.." && pwd)
target=${1:?target}
tag=${2:?version tag}
core=${3:?numeric version}
app=${4:?staged application}
output=${5:?output file}
root=$(mktemp -d "${RUNNER_TEMP:-${TMPDIR:-/tmp}}/onecut-package.XXXXXXXX")
trap 'rm -rf "$root"' EXIT

case "$target" in
    darwin-*)
        plist="$app/Info.plist"
        plutil -create xml1 "$plist"
        plutil -insert CFBundleName -string OneCut "$plist"
        plutil -insert CFBundleDisplayName -string OneCut "$plist"
        plutil -insert CFBundleIdentifier -string com.onecut.desktop "$plist"
        plutil -insert CFBundleExecutable -string onecut "$plist"
        plutil -insert CFBundlePackageType -string APPL "$plist"
        plutil -insert CFBundleShortVersionString -string "$core" "$plist"
        plutil -insert CFBundleVersion -string "$core" "$plist"
        plutil -insert LSMinimumSystemVersion -string 15.0 "$plist"
        plutil -insert NSHighResolutionCapable -bool YES "$plist"
        plutil -insert NSMicrophoneUsageDescription -string 'OneCut uses the microphone to record timeline voiceovers.' "$plist"
        plutil -insert CFBundleIconFile -string OneCut.icns "$plist"
        iconset="$root/OneCut.iconset"
        mkdir -p "$iconset"
        for size in 16 32 128 256 512; do
            sips -z "$size" "$size" "$repo/icon.png" --out "$iconset/icon_${size}x${size}.png" >/dev/null
            sips -z "$((2*size))" "$((2*size))" "$repo/icon.png" --out "$iconset/icon_${size}x${size}@2x.png" >/dev/null
        done
        iconutil -c icns -o "$app/Resources/OneCut.icns" "$iconset"
        plutil -lint "$plist"
        bundle=$(dirname "$app")
        codesign --force --sign - --timestamp=none "$bundle"
        codesign --verify --deep --strict "$bundle"
        image=$(dirname "$bundle")
        ln -s /Applications "$image/Applications"
        hdiutil create -fs HFS+ -format UDZO -volname OneCut -srcfolder "$image" "$output"
        hdiutil verify "$output"
        ;;
    windows-*)
        makensis -WX "-DSTAGE=$app" "-DOUTPUT=$output" "-DVERSION=${tag#v}" \
            "$repo/scripts/release/onecut.nsi"
        python3 "$repo/scripts/release/verify-binaries.py" nsis "$output"
        ;;
    linux-*)
        arch=${target#linux-}
        version=$(python3 "$repo/scripts/release/version.py" deb "$tag")
        mkdir -p "$root/DEBIAN" "$root/usr/lib" "$root/usr/bin" \
            "$root/usr/share/doc" "$root/usr/share/applications" "$root/usr/share/pixmaps"
        mv "$app" "$root/usr/lib/onecut"
        mv "$root/usr/lib/onecut/Documentation" "$root/usr/share/doc/onecut"
        cp "$root/usr/share/doc/onecut/OneCut-LICENSE" "$root/usr/share/doc/onecut/copyright"
        install -m 755 "$repo/scripts/rc/onecut-linux" "$root/usr/bin/onecut"
        install -m 644 "$repo/scripts/rc/onecut.desktop" "$root/usr/share/applications/onecut.desktop"
        install -m 644 "$repo/icon.png" "$root/usr/share/pixmaps/onecut.png"
        sed -e "s/@ARCH@/$arch/" -e "s/^Version:.*/Version: $version/" \
            -e 's/^Maintainer:.*/Maintainer: OneCut <282105885+tangoui@users.noreply.github.com>/' \
            "$repo/scripts/rc/onecut-deb-control" >"$root/DEBIAN/control"
        chmod 755 "$root"
        dpkg-deb --root-owner-group --build "$root" "$output"
        [[ $(dpkg-deb -f "$output" Architecture) == "$arch" ]]
        [[ $(dpkg-deb -f "$output" Version) == "$version" ]]
        ;;
    *) exit 2 ;;
esac
