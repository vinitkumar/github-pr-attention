#!/usr/bin/env bash
set -euo pipefail

# Bundle native dependencies alongside the binary. The AppImage runtime uses the host GPU.
cd "$(dirname "$0")/../.."
target="$PWD/desktop/target"
arch=$(uname -m)
case "$arch" in
  x86_64) digest=c20cd71e3a4e3b80c3483cef793cda3f4e990aca14014d23c544ca3ce1270b4d ;;
  aarch64) digest=620095110d693282b8ebeb244a95b5e911cf8f65f76c88b4b47d16ae6346fcff ;;
  *) echo "Unsupported Linux architecture: $arch" >&2; exit 1 ;;
esac

cargo build --release --locked --manifest-path desktop/Cargo.toml
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tool="$work/linuxdeploy"
release=1-alpha-20251107-1
curl --fail --location --retry 3 -o "$tool" "https://github.com/linuxdeploy/linuxdeploy/releases/download/$release/linuxdeploy-$arch.AppImage"
echo "$digest  $tool" | sha256sum -c -
chmod +x "$tool"
cd "$work"
"$tool" --appimage-extract >/dev/null
export OUTPUT="$target/PR-Attention-linux-$arch.AppImage"
export APPIMAGE_EXTRACT_AND_RUN=1
# Use the host keyboard parser with its matching X11 Compose tables.
"$work/squashfs-root/AppRun" --appdir "$work/AppDir" \
    --exclude-library='libxkbcommon.so.*' --exclude-library='libxkbcommon-x11.so.*' \
    --executable "$target/release/pr-attention-desktop" \
    --desktop-file "$target/../linux/pr-attention.desktop" \
    --icon-file "$target/../linux/pr-attention.png" --output appimage
