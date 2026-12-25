#!/bin/sh
# Builds dist/OmniWebServer (ows.exe and the desktop window) and the Windows installer.
# Needs Go 1.22+, Rust with the Visual Studio C++ build tools (https://rustup.rs) and NSIS 3 (makensis; on Debian/Ubuntu: apt install nsis).
# On Windows run it from Git Bash (bash build.sh) or double-click build.cmd.
set -eu
cd "$(dirname "$0")"
VERSION=$(sed -n 's/^const appVersion = "\(.*\)"/\1/p' app.go)

# makensis: PATH first, then the default NSIS install folders on Windows.
MAKENSIS=$(command -v makensis || true)
for p in "/c/Program Files (x86)/NSIS/makensis.exe" "/c/Program Files/NSIS/makensis.exe"; do
	[ -n "$MAKENSIS" ] || { [ -x "$p" ] && MAKENSIS=$p; } || true
done
command -v cargo >/dev/null || { echo "cargo not found: install Rust (https://rustup.rs)" >&2; exit 1; }
[ -n "$MAKENSIS" ] || { echo "makensis not found: install NSIS 3 (https://nsis.sourceforge.io)" >&2; exit 1; }

# Start from an empty dist, so only this version's files are left.
rm -rf dist
mkdir -p dist/OmniWebServer
go test ./...
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o dist/OmniWebServer/ows.exe .
# Same program without a console window, for shortcuts and autostart.
GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -H windowsgui" -o dist/OmniWebServer/owsw.exe .
# The desktop window. The pages in web/ are built in; no Node.js needed.
(cd desktop && cargo build --release --locked)
cp desktop/target/release/OmniDesktop.exe dist/OmniWebServer/
cp README.md LICENSE CREDITS.md dist/OmniWebServer/
(cd installer && "$MAKENSIS" -V2 -DVERSION="$VERSION" -DSRCDIR=../dist/OmniWebServer -DOUTFILE="../dist/OmniWebServer-$VERSION-Setup.exe" omni.nsi)
# Portable zip (Go only, no Python needed).
(cd dist && rm -f "OmniWebServer-$VERSION-portable.zip" && go run ../scripts/zipdist.go "OmniWebServer-$VERSION-portable.zip" \
	OmniWebServer/ows.exe OmniWebServer/owsw.exe OmniWebServer/OmniDesktop.exe OmniWebServer/README.md OmniWebServer/LICENSE OmniWebServer/CREDITS.md)
ls -la dist
