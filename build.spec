# PyInstaller 打包配置：  .venv\Scripts\python.exe -m PyInstaller build.spec --noconfirm
import sys
from pathlib import Path

from PyInstaller.utils.hooks import collect_data_files, collect_submodules

macos = sys.platform == "darwin"

hiddenimports = collect_submodules('yt_dlp_ejs') + ['curl_cffi', 'zxingcpp']
# app/fonts：界面英文字体 VDSans / VDSerif（Hanken Grotesk、Source Serif 4 子集，OFL 授权）；界面图标用 QtSvg 渲染
datas = [('app/icon.ico', 'app'), ('app/fonts', 'app/fonts')] + collect_data_files('yt_dlp_ejs')
# 记下自带的 yt-dlp 版本：在线更新过的内核只有比它新时才用（app/core_update.py）
import os  # noqa: E402
import yt_dlp.version as _ytv  # noqa: E402
os.makedirs('build', exist_ok=True)
with open('build/ytdlp_version.txt', 'w', encoding='utf-8') as _f:
    _f.write(_ytv.__version__)
datas += [('notices/common.txt', 'notices'), ('notices/windows.txt', 'notices')]
datas.append(('build/ytdlp_version.txt', '.'))
# 记下自带的依赖库版本：在线更新内核前核对新内核的要求，对不上就不装（app/core_update.py 的 dep_conflicts）
import json  # noqa: E402
from importlib import metadata as _md  # noqa: E402
_deps = {}
for _name in ('curl-cffi', 'websockets', 'requests', 'urllib3', 'certifi', 'brotli', 'mutagen', 'pycryptodomex'):
    try:
        _deps[_name] = _md.version(_name)
    except _md.PackageNotFoundError:
        pass
with open('build/bundled_deps.json', 'w', encoding='utf-8') as _f:
    json.dump(_deps, _f)
datas.append(('build/bundled_deps.json', '.'))

excludes = ['tkinter', 'unittest', 'pydoc', 'PySide6.QtNetwork', 'PySide6.QtQml', 'PySide6.QtQuick',
            'PySide6.QtSql', 'PySide6.QtTest', 'PySide6.QtXml', 'PySide6.QtOpenGL', 'PySide6.QtPdf',
            'PySide6.QtDBus', 'PySide6.QtConcurrent', 'PySide6.QtPrintSupport']

# 网盘解析下载引擎（Go 编写，源码在 pan/；打包.bat 会先编译它）放进 _internal，由 app/pan.py 启动
binaries = [('pan/bin/pan-engine.exe', '.')]
if macos:
    media = Path(os.environ['LINKDOWNLOADER_MEDIA_DIR']).resolve()
    binaries = [('pan/bin/pan-engine', '.'), (str(media / 'deno'), 'runtime')]
    binaries += [(str(media / name), 'ffmpeg') for name in ('ffmpeg', 'ffprobe')]
    datas += [('LICENSE', '.'), ('使用说明-macOS.md', '.')]
    # 某些 Python 构建在创建 SSLContext 时会载入随发行版提供的拒信清单。
    # PyInstaller 只自动收集 Python 模块，清单需要放在冻结后 ssl 模块所在的目录。
    import ssl
    rejected_cas = Path(ssl.__file__).with_name('codex-rejected-cas.pem')
    if rejected_cas.is_file():
        datas.append((str(rejected_cas), '.'))


a = Analysis(['main.py'], pathex=['.'], hiddenimports=hiddenimports, datas=datas, binaries=binaries, excludes=excludes)
pyz = PYZ(a.pure)
icon = 'build/LinkDownloader.icns' if macos else 'app/icon.ico'
exe = EXE(pyz, a.scripts, [], exclude_binaries=True, name='LinkDownloader' if macos else '链接解析下载器',
          icon=icon, console=False, upx=False, target_arch='arm64' if macos else None)
coll = COLLECT(exe, a.binaries, a.datas, name='链接解析下载器', upx=False)
if macos:
    from app import APP_NAME, APP_VERSION

    bundle = BUNDLE(
        coll, name=APP_NAME + '.app', icon=icon,
        bundle_identifier='io.github.moyerzhang.linkdownloader.macos',
        version=APP_VERSION,
        info_plist={
            'CFBundleDisplayName': APP_NAME,
            'CFBundleName': APP_NAME,
            'CFBundleShortVersionString': APP_VERSION,
            'LSMinimumSystemVersion': '15.0',
            'NSHighResolutionCapable': True,
        },
    )
