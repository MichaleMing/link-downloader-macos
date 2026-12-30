"""准备 macOS 应用内嵌的媒体组件（下载用）：FFmpeg/FFprobe 9.1 与 Deno 2.7.6，arm64。

在 CI / 本地构建前显式运行本脚本，把三个可执行文件下载、校验并解压到 build/macos-media，
再把 LINKDOWNLOADER_MEDIA_DIR 指向该目录传给 tools/build_macos.sh（打包进 .app）：
- Contents/Frameworks/ffmpeg/ffmpeg
- Contents/Frameworks/ffmpeg/ffprobe
- Contents/Frameworks/runtime/deno

不把大二进制提交进仓库。每个下载包和可执行文件都按固定 SHA-256 校验；网络失败或校验不通过
直接报错退出，不会把损坏或不完整的文件打进安装包。

用法：
  python -X utf8 tools/fetch_macos_media.py [--output build/macos-media] [--cache-dir DIR] [--force]
  python -X utf8 tools/fetch_macos_media.py --verify-only build/macos-media
"""
import argparse
import hashlib
import os
import platform
import shutil
import sys
import tarfile
import tempfile
import time
import urllib.parse
import urllib.request
import zipfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DEFAULT_OUTPUT = ROOT / 'build' / 'macos-media'
USER_AGENT = 'LinkDownloader-macOS-build/1.0'
TIMEOUT = 60

# 固定版本与校验值：
# - FFmpeg/FFprobe 9.1 来自 ffmpeg.martin-riedl.de 的 macOS arm64 静态构建（含 libass）
# - Deno 2.7.6 来自 @deno/darwin-arm64（npm 包）或官方 GitHub Release（两者内嵌的 deno 完全相同）
# 来源：target/main 使用说明-macOS.md（应用内置 FFmpeg 9.1、FFprobe 9.1 和 Deno 2.7.6）
MEDIA = {
    'ffmpeg': {
        'version': '9.1',
        'sha256': 'bc18dd239c4e699e080f0d92d3707004a160da54e12f8d4946e4145080143d40',
        'sources': [
            (
                'https://ffmpeg.martin-riedl.de/download/macos/arm64/1795207104_9.1/ffmpeg.zip',
                '1f66e9a690a7f1c9e60b012379f8869c11818d1797f45b21dbb2f2564ba61ae1',
                'ffmpeg',
            ),
        ],
    },
    'ffprobe': {
        'version': '9.1',
        'sha256': '9f0f5582b5d59c26279309b71fa8d7e2cec23910a2dfb0212e6724f2e18a521d',
        'sources': [
            (
                'https://ffmpeg.martin-riedl.de/download/macos/arm64/1795207104_9.1/ffprobe.zip',
                '6ef2df5f575042923a28537ab37adf936f28bf3e7b85de23a1447ed447ec1dbd',
                'ffprobe',
            ),
        ],
    },
    'deno': {
        'version': '2.7.6',
        'sha256': '72c5fe6b9b036fb4efd553a2d8b7650cd802f5301e8fc3f94ec289e2b77ead51',
        'sources': [
            (
                'https://registry.npmjs.org/@deno/darwin-arm64/-/darwin-arm64-2.7.6.tgz',
                '07517be56dd65949c4857832a246a136dddefcbcd2ce9ad9a9389a61b372e15d',
                'package/deno',
            ),
            (
                'https://github.com/denoland/deno/releases/download/v2.7.6/deno-aarch64-apple-darwin.zip',
                '316876e652fe839eec6e4223fb4e685bc8591897ef41889a3f614540e2ba7cda',
                'deno',
            ),
        ],
    },
}


def _say(message):
    print(message, file=sys.stderr, flush=True)


def _sha256(path):
    h = hashlib.sha256()
    with open(path, 'rb') as f:
        while chunk := f.read(1024 * 1024):
            h.update(chunk)
    return h.hexdigest()


def _archive_name(url):
    name = Path(urllib.parse.urlsplit(url).path).name
    return name or 'media-archive'


def _download(url, dest):
    last = None
    for attempt in range(1, 4):
        try:
            req = urllib.request.Request(url, headers={'User-Agent': USER_AGENT})
            with urllib.request.urlopen(req, timeout=TIMEOUT) as resp, open(dest, 'wb') as f:
                while chunk := resp.read(1024 * 256):
                    f.write(chunk)
            if dest.stat().st_size <= 0:
                raise RuntimeError('下载内容为空')
            return
        except Exception as exc:  # noqa: BLE001
            last = exc
            if attempt < 3:
                time.sleep(attempt)
    raise RuntimeError(f'下载失败：{url}：{last}')


def _extract_member(archive_path, member_name, dest):
    """只取压缩包里指定的普通文件，不按全路径解压。"""
    name = member_name.lstrip('./')
    lower = archive_path.name.lower()
    dest = Path(dest)
    if lower.endswith(('.tgz', '.tar.gz')):
        with tarfile.open(archive_path, 'r:gz') as tf:
            member = next((m for m in tf.getmembers() if m.name.lstrip('./') == name), None)
            if member is None or not member.isfile():
                raise RuntimeError(f'压缩包里找不到普通文件 {member_name}：{archive_path.name}')
            src = tf.extractfile(member)
            if src is None:
                raise RuntimeError(f'无法读取 {member_name}：{archive_path.name}')
            with src, open(dest, 'wb') as dst:
                shutil.copyfileobj(src, dst, 1024 * 1024)
        return
    with zipfile.ZipFile(archive_path) as zf:
        info = next((i for i in zf.infolist() if i.filename.lstrip('./') == name), None)
        if info is None or info.is_dir():
            raise RuntimeError(f'压缩包里找不到普通文件 {member_name}：{archive_path.name}')
        with zf.open(info) as src, open(dest, 'wb') as dst:
            shutil.copyfileobj(src, dst, 1024 * 1024)


def verify_directory(folder, manifest=None):
    """核对目录内三个可执行文件都在、可执行且 SHA-256 与固定清单一致。"""
    manifest = MEDIA if manifest is None else manifest
    folder = Path(folder)
    for name, info in manifest.items():
        path = folder / name
        if not path.is_file():
            raise RuntimeError(f'媒体组件不完整：缺少 {path}')
        if not os.access(path, os.X_OK):
            raise RuntimeError(f'媒体组件不可执行：{path}')
        got = _sha256(path)
        if got != info['sha256']:
            raise RuntimeError(f'{name} 校验不通过：{path}（期望 {info["sha256"]}，实际 {got}）')
    return True


def fetch_media(output=DEFAULT_OUTPUT, force=False, cache_dir=None):
    """下载并校验三个媒体组件到 output；成功返回 output 目录，stdout 只输出该路径由调用方捕获。"""
    output = Path(output).resolve()
    if not force:
        try:
            verify_directory(output)
            _say(f'媒体组件已就绪：{output}')
            return output
        except RuntimeError:
            pass
    output.mkdir(parents=True, exist_ok=True)
    cache = Path(cache_dir).resolve() if cache_dir else None
    if cache:
        cache.mkdir(parents=True, exist_ok=True)
    for name, info in MEDIA.items():
        dest = output / name
        if not force and dest.is_file() and os.access(dest, os.X_OK) and _sha256(dest) == info['sha256']:
            _say(f'{name} {info["version"]} 已就绪')
            continue
        errors = []
        for url, archive_sha, member in info['sources']:
            try:
                _say(f'获取 {name} {info["version"]}：{url}')
                with tempfile.TemporaryDirectory(dir=output, prefix=f'.{name}-') as tmp:
                    tmp = Path(tmp)
                    archive = tmp / _archive_name(url)
                    cached = cache / archive.name if cache else None
                    if cached and cached.is_file() and _sha256(cached) == archive_sha:
                        shutil.copyfile(cached, archive)
                    else:
                        _download(url, archive)
                        if cached:
                            shutil.copyfile(archive, cached)
                    got = _sha256(archive)
                    if got != archive_sha:
                        raise RuntimeError(f'压缩包校验不通过：{url}（期望 {archive_sha}，实际 {got}）')
                    extracted = tmp / name
                    _extract_member(archive, member, extracted)
                    got_bin = _sha256(extracted)
                    if got_bin != info['sha256']:
                        raise RuntimeError(f'{name} 校验不通过：{url}（期望 {info["sha256"]}，实际 {got_bin}）')
                    os.chmod(extracted, 0o755)
                    os.replace(extracted, dest)
                break
            except Exception as exc:  # noqa: BLE001
                errors.append(f'{url}：{exc}')
                _say(f'{name} 从该来源获取失败：{exc}')
        else:
            raise RuntimeError(f'无法获取 {name} {info["version"]}：\n  ' + '\n  '.join(errors))
    version_path = output / 'deno_version.txt'
    tmp_version = output / '.deno_version.txt.tmp'
    tmp_version.write_text(MEDIA['deno']['version'] + '\n', encoding='utf-8')
    os.replace(tmp_version, version_path)
    verify_directory(output)
    return output


def main(argv=None):
    parser = argparse.ArgumentParser(description='下载并校验 macOS arm64 版 FFmpeg、FFprobe、Deno')
    parser.add_argument('--output', default=str(DEFAULT_OUTPUT), help='解压输出目录（默认 build/macos-media）')
    parser.add_argument('--cache-dir', default='', help='可选：缓存下载压缩包的目录')
    parser.add_argument('--force', action='store_true', help='即使输出目录已有相同文件也重新下载')
    parser.add_argument('--verify-only', metavar='DIR', help='只校验目录内三个媒体组件，不下载')
    args = parser.parse_args(argv)
    if args.verify_only:
        try:
            verify_directory(args.verify_only)
        except Exception as exc:  # noqa: BLE001
            print(f'媒体组件校验失败：{exc}', file=sys.stderr)
            return 1
        print('MEDIA_OK')
        return 0
    if sys.platform != 'darwin' or platform.machine().lower() not in ('arm64', 'aarch64'):
        print('请在 Apple 芯片（arm64）的 macOS 上运行媒体组件准备脚本。', file=sys.stderr)
        return 1
    try:
        out = fetch_media(args.output, force=args.force, cache_dir=args.cache_dir or None)
    except Exception as exc:  # noqa: BLE001
        print(f'准备媒体组件失败：{exc}', file=sys.stderr)
        return 1
    print(out)
    return 0


if __name__ == '__main__':
    sys.exit(main())
