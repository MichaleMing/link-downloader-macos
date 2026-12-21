#!/bin/bash
set -euo pipefail

cd "$(dirname "$0")/.."
if [[ $(uname -sm) != 'Darwin arm64' ]]; then
    echo '请在 Apple 芯片的 Mac 上运行这个构建脚本。' >&2
    exit 1
fi
: "${LINKDOWNLOADER_MEDIA_DIR:?请指定包含 ffmpeg、ffprobe 和 deno 的目录}"
export LINKDOWNLOADER_MEDIA_DIR
for helper in ffmpeg ffprobe deno; do
    if [[ ! -x "$LINKDOWNLOADER_MEDIA_DIR/$helper" ]]; then
        echo "找不到可执行组件 $LINKDOWNLOADER_MEDIA_DIR/$helper" >&2
        exit 1
    fi
done

CGO_ENABLED=0 "${LINKDOWNLOADER_GO:-go}" -C pan build -tags nowebtorrent,purego_utp \
    -trimpath -ldflags '-s -w' -o bin/pan-engine ./cmd/pan-engine

mkdir -p build/LinkDownloader.iconset
icon='图标设计/星芒落点/图标_1024.png'
for size in 16 32 128 256 512; do
    sips -z "$size" "$size" "$icon" --out "build/LinkDownloader.iconset/icon_${size}x${size}.png" >/dev/null
    twice=$((size * 2))
    sips -z "$twice" "$twice" "$icon" --out "build/LinkDownloader.iconset/icon_${size}x${size}@2x.png" >/dev/null
done
# ICNS 使用 PNG 帧。直接组装可避免系统图标服务对构建目录的限制。
"${LINKDOWNLOADER_PYTHON:-python3}" - <<'PYICON'
from pathlib import Path
import struct

directory = Path('build/LinkDownloader.iconset')
frames = [
    (b'icp4', '16x16'), (b'icp5', '32x32'), (b'ic07', '128x128'),
    (b'ic08', '256x256'), (b'ic09', '512x512'), (b'ic11', '16x16@2x'),
    (b'ic12', '32x32@2x'), (b'ic13', '128x128@2x'), (b'ic14', '256x256@2x'),
    (b'ic10', '512x512@2x'),
]
chunks = bytearray()
for kind, size in frames:
    png = (directory / f'icon_{size}.png').read_bytes()
    chunks.extend(struct.pack('>4sI', kind, len(png) + 8))
    chunks.extend(png)
Path('build/LinkDownloader.icns').write_bytes(struct.pack('>4sI', b'icns', len(chunks) + 8) + chunks)
PYICON

"${LINKDOWNLOADER_PYTHON:-python3}" -m PyInstaller --noconfirm "$@" build.spec
