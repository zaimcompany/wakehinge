#!/bin/sh
set -eu

umask 022
export TZ=UTC
export LC_ALL=C
export COPYFILE_DISABLE=1

root=$(CDPATH='' cd -- "$(dirname -- "$0")/.." && pwd -P)
cd "$root"

version=${VERSION:-$(cat cmd/wakehinge/VERSION)}
case "$version" in
    ''|*[!0-9.]*)
        printf 'VERSION must have the form 0.1.0.\n' >&2
        exit 1
        ;;
esac
if ! printf '%s\n' "$version" | grep -Eq '^[0-9]+\.[0-9]+\.[0-9]+$'; then
    printf 'VERSION must have the form 0.1.0.\n' >&2
    exit 1
fi

SOURCE_DATE_EPOCH=${SOURCE_DATE_EPOCH:-315532800}
export SOURCE_DATE_EPOCH
case "$SOURCE_DATE_EPOCH" in
    ''|*[!0-9]*)
        printf 'SOURCE_DATE_EPOCH must be a Unix timestamp.\n' >&2
        exit 1
        ;;
esac
archive_time=$(date -u -d "@$SOURCE_DATE_EPOCH" '+%Y%m%d%H%M.%S' 2>/dev/null ||
    date -u -r "$SOURCE_DATE_EPOCH" '+%Y%m%d%H%M.%S')
zip_time=$archive_time
if [ "$SOURCE_DATE_EPOCH" -lt 315532800 ]; then
    zip_time=198001010000.00
fi

for tool in go zip tar gzip xcrun sips iconutil; do
    if ! command -v "$tool" >/dev/null 2>&1; then
        printf 'Required build tool is missing: %s\n' "$tool" >&2
        exit 1
    fi
done
if ! command -v dpkg-deb >/dev/null 2>&1 && ! command -v docker >/dev/null 2>&1; then
    printf 'Install dpkg-deb or Docker to build the Debian packages.\n' >&2
    exit 1
fi

dist="$root/dist"
mkdir -p "$dist"
stage=$(mktemp -d "$dist/.build.XXXXXXXX")
trap 'find "$stage" -depth -delete' EXIT
trap 'exit 1' HUP INT TERM
artifacts="$stage/artifacts"
mkdir "$artifacts"

prepare_notices() {
    go_root=$(go env GOROOT)
    printf 'Go runtime, standard library, and bundled golang.org/x/{crypto,net,sys,text} packages\n%s\n\n' "$(go env GOVERSION)"
    for document in LICENSE PATENTS; do
        cat "$go_root/$document"
        for dependency in crypto net sys text; do
            vendor_document="$go_root/src/vendor/golang.org/x/$dependency/$document"
            if ! cmp -s "$go_root/$document" "$vendor_document"; then
                printf '\ngolang.org/x/%s %s\n\n' "$dependency" "$document"
                cat "$vendor_document"
            fi
        done
        printf '\n'
    done
    cat scripts/third-party-notices.txt
}

prepare_icons() {
    logo="$root/assets/brand/wakehinge.png"
    iconset="$stage/WakeHinge.iconset"
    mkdir "$iconset" "$stage/icons"
    for size in 16 24 32 48 64 128 256 512 1024; do
        sips --resampleHeightWidth "$size" "$size" "$logo" --out "$stage/icons/$size.png" >/dev/null
    done
    for size in 16 32 128 256 512; do
        cp "$stage/icons/$size.png" "$iconset/icon_${size}x${size}.png"
        cp "$stage/icons/$((size * 2)).png" "$iconset/icon_${size}x${size}@2x.png"
    done
    iconutil --convert icns --output "$stage/WakeHinge.icns" "$iconset"
}

build() {
    target_os=$1
    target_arch=$2
    executable=$3
    package=${4:-./cmd/wakehinge}
    flags="-s -w -X main.releaseVersion=$version"
    if [ "$target_os" = windows ]; then
        flags="$flags -H=windowsgui"
    fi
    printf 'Building %s for %s/%s\n' "$package" "$target_os" "$target_arch"
    GOOS=$target_os GOARCH=$target_arch CGO_ENABLED=0 \
        go build -trimpath -buildvcs=false -ldflags "$flags" -o "$executable" "$package"
}

package_macos() {
    arch=$1
    mac_stage="$stage/macos-$arch"
    bundle="$mac_stage/WakeHinge.app"
    mkdir -p "$bundle/Contents/MacOS" "$bundle/Contents/Resources"
    cp "$stage/WakeHinge.icns" "$bundle/Contents/Resources/WakeHinge.icns"
    cp "$stage/THIRD-PARTY-NOTICES.txt" internal/aiprompt/ai-prompt-*.txt "$bundle/Contents/Resources/"
    build darwin "$arch" "$bundle/Contents/MacOS/wakehinge"
    case "$arch" in
        amd64) swift_arch=x86_64 ;;
        arm64) swift_arch=arm64 ;;
    esac
    xcrun swiftc -O -target "$swift_arch-apple-macos13.0" \
        scripts/macos-desktop/main.swift scripts/macos-desktop/Language.swift scripts/macos-desktop/UpdateInstaller.swift \
        -o "$bundle/Contents/MacOS/launch-wakehinge"
    cat > "$bundle/Contents/Info.plist" <<PLIST
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
    <key>CFBundleDevelopmentRegion</key>
    <string>en</string>
    <key>CFBundleLocalizations</key>
    <array><string>en</string><string>tr</string></array>
    <key>CFBundleDisplayName</key>
    <string>WakeHinge</string>
    <key>CFBundleExecutable</key>
    <string>launch-wakehinge</string>
    <key>CFBundleIdentifier</key>
    <string>com.zaimcompany.wakehinge</string>
    <key>CFBundleIconFile</key>
    <string>WakeHinge.icns</string>
    <key>CFBundleName</key>
    <string>WakeHinge</string>
    <key>CFBundlePackageType</key>
    <string>APPL</string>
    <key>CFBundleShortVersionString</key>
    <string>$version</string>
    <key>CFBundleVersion</key>
    <string>$version</string>
    <key>LSMinimumSystemVersion</key>
    <string>13.0</string>
    <key>NSHumanReadableCopyright</key>
    <string>Copyright © 2026 ZAIM.COMPANY and WakeHinge contributors</string>
</dict>
</plist>
PLIST
    cp LICENSE "$mac_stage/"
    cp scripts/package-readme.md "$mac_stage/README.md"
    if command -v codesign >/dev/null 2>&1; then
        codesign --force --sign - --timestamp=none "$bundle/Contents/MacOS/wakehinge"
        codesign --force --sign - --timestamp=none "$bundle"
        codesign --verify --strict --deep "$bundle"
    fi
    find "$mac_stage" -exec touch -t "$zip_time" {} +
    (cd "$mac_stage" && zip -qrX "$artifacts/wakehinge-$version-macos-$arch.zip" "WakeHinge.app" LICENSE README.md)
}

package_linux() {
    arch=$1
    linux_stage="$stage/linux-$arch"
    mkdir "$linux_stage"
    build linux "$arch" "$linux_stage/wakehinge"
    cp LICENSE "$linux_stage/"
    cp "$stage/THIRD-PARTY-NOTICES.txt" "$linux_stage/"
    cp scripts/package-readme.md "$linux_stage/README.md"
    cp internal/aiprompt/ai-prompt-*.txt "$linux_stage/"
    install -m 0755 scripts/linux-desktop/wakehinge-gtk "$linux_stage/wakehinge-gtk"
    install -m 0644 "$stage/icons/256.png" "$linux_stage/wakehinge.png"
    find "$linux_stage" -exec touch -t "$archive_time" {} +
    if tar --version | grep -q 'GNU tar'; then
        tar --format=ustar --owner=0 --group=0 -cf "$linux_stage.tar" -C "$linux_stage" wakehinge wakehinge-gtk wakehinge.png ai-prompt-en.txt ai-prompt-tr.txt LICENSE README.md THIRD-PARTY-NOTICES.txt
    else
        tar --format=ustar --uid 0 --gid 0 --uname root --gname root -cf "$linux_stage.tar" -C "$linux_stage" wakehinge wakehinge-gtk wakehinge.png ai-prompt-en.txt ai-prompt-tr.txt LICENSE README.md THIRD-PARTY-NOTICES.txt
    fi
    gzip -n -c "$linux_stage.tar" > "$artifacts/wakehinge-$version-linux-$arch.tar.gz"

    deb_stage="$stage/deb-$arch"
    mkdir -p "$deb_stage/DEBIAN" "$deb_stage/usr/bin" "$deb_stage/usr/share/applications" \
        "$deb_stage/usr/share/doc/wakehinge"
    install -m 0755 "$linux_stage/wakehinge" "$deb_stage/usr/bin/wakehinge"
    install -m 0755 scripts/linux-desktop/wakehinge-gtk "$deb_stage/usr/bin/wakehinge-gtk"
    mkdir -p "$deb_stage/usr/share/wakehinge"
    install -m 0644 internal/aiprompt/ai-prompt-*.txt "$deb_stage/usr/share/wakehinge/"
    install -m 0644 LICENSE "$deb_stage/usr/share/doc/wakehinge/copyright"
    install -m 0644 "$stage/THIRD-PARTY-NOTICES.txt" "$deb_stage/usr/share/doc/wakehinge/"
    install -m 0644 scripts/package-readme.md "$deb_stage/usr/share/doc/wakehinge/README.md"
    for size in 16 24 32 48 64 128 256 512; do
        icon_dir="$deb_stage/usr/share/icons/hicolor/${size}x${size}/apps"
        mkdir -p "$icon_dir"
        install -m 0644 "$stage/icons/$size.png" "$icon_dir/com.zaimcompany.wakehinge.png"
    done
    cat > "$deb_stage/DEBIAN/control" <<CONTROL
Package: wakehinge
Version: $version
Section: utils
Priority: optional
Architecture: $arch
Maintainer: ZAIM.COMPANY <info@zaimcompany.com>
Homepage: https://github.com/zaimcompany/wakehinge
Depends: systemd, python3, python3-gi, gir1.2-gtk-3.0
Description: Keeps the computer awake while AI tasks run
 WakeHinge provides a local control panel and an API for letting
 AI tasks keep the system awake while they are running.
CONTROL
    cat > "$deb_stage/usr/share/applications/com.zaimcompany.wakehinge.desktop" <<'DESKTOP'
[Desktop Entry]
Type=Application
Name=WakeHinge
Comment=Keep the computer awake while AI tasks run
Comment[tr]=Yapay zekâ görevleri çalışırken bilgisayarı uyanık tut
Exec=/usr/bin/wakehinge-gtk
TryExec=/usr/bin/wakehinge-gtk
Icon=com.zaimcompany.wakehinge
Terminal=false
Categories=Utility;
DESKTOP
    find "$deb_stage" -exec touch -t "$archive_time" {} +
    deb_file="wakehinge_${version}_${arch}.deb"
    if command -v dpkg-deb >/dev/null 2>&1; then
        dpkg-deb -Zgzip --root-owner-group --build "$deb_stage" "$artifacts/$deb_file"
    else
        docker run --rm --network none --user "$(id -u):$(id -g)" \
            -e SOURCE_DATE_EPOCH -v "$stage:/release" \
            "${DEB_DOCKER_IMAGE:-golang:1.24-bookworm}" \
            dpkg-deb -Zgzip --root-owner-group --build "/release/deb-$arch" "/release/artifacts/$deb_file"
    fi
}

package_windows() {
    arch=$1
    windows_stage="$stage/windows-$arch"
    mkdir "$windows_stage"
    build windows "$arch" "$windows_stage/WakeHinge.exe"
    "$stage/tools/go-winres" patch --no-backup --in scripts/windows-resources.json \
        --product-version "$version" --file-version "$version" "$windows_stage/WakeHinge.exe"
    cp LICENSE "$windows_stage/"
    cp "$stage/THIRD-PARTY-NOTICES.txt" "$windows_stage/"
    cp scripts/package-readme.md "$windows_stage/README.md"
    find "$windows_stage" -exec touch -t "$zip_time" {} +
    (cd "$windows_stage" && zip -qX "$artifacts/wakehinge-$version-windows-$arch.zip" "WakeHinge.exe" LICENSE README.md THIRD-PARTY-NOTICES.txt)
}

prepare_icons
prepare_notices > "$stage/THIRD-PARTY-NOTICES.txt"
GOBIN="$stage/tools" go install github.com/tc-hib/go-winres@v0.3.3
for architecture in amd64 arm64; do
    package_macos "$architecture"
    package_linux "$architecture"
    package_windows "$architecture"
done

(
    cd "$artifacts"
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum *.deb *.tar.gz *.zip > SHA256SUMS
    else
        shasum -a 256 *.deb *.tar.gz *.zip > SHA256SUMS
    fi
)
mv "$artifacts"/*.deb "$artifacts"/*.tar.gz "$artifacts"/*.zip "$dist/"
mv "$artifacts/SHA256SUMS" "$dist/SHA256SUMS"
printf 'Release packages are available in %s\n' "$dist"
