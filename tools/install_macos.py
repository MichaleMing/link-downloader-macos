"""Install a trusted local build, retiring the previous app only after startup."""
import plistlib
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

TARGET = Path('/Applications/链接解析下载器.app')


def verify(app):
    if app.is_symlink() or not app.is_dir():
        raise ValueError('Invalid application path')
    info = plistlib.loads((app / 'Contents/Info.plist').read_bytes())
    if info['CFBundleIdentifier'] != 'io.github.moyerzhang.linkdownloader.macos':
        raise ValueError('Unexpected application identifier')
    subprocess.run(['/usr/bin/codesign', '--verify', '--deep', '--strict', app],
                   timeout=25, check=True)


def running():
    result = subprocess.run(['/usr/bin/pgrep', '-x', 'LinkDownloader'],
                            capture_output=True, text=True, timeout=5)
    if result.returncode == 1:
        return False
    result.check_returncode()
    for pid in result.stdout.split():
        proc = subprocess.run(['/bin/ps', '-p', pid, '-o', 'comm='],
                              capture_output=True, text=True, check=True, timeout=5)
        if proc.stdout.strip() != str(TARGET / 'Contents/MacOS/LinkDownloader'):
            raise RuntimeError('请先退出其他副本')
    return True


def install(source):
    verify(source)
    verify(TARGET)
    if running():
        raise RuntimeError('请先退出下载器')
    # Same filesystem for rename, no discoverable .app for the rollback copy.
    folder = Path(tempfile.mkdtemp(prefix='.linkdownloader-', dir=TARGET.parent))
    stage = folder / TARGET.name
    previous = folder / 'previous'
    try:
        subprocess.run(['/usr/bin/ditto', source, stage], timeout=60, check=True)
        verify(stage)
        if running():
            raise RuntimeError('下载器已重新打开')
        TARGET.rename(previous)
        try:
            stage.rename(TARGET)
            verify(TARGET)
            subprocess.run(['/usr/bin/open', TARGET], timeout=10, check=True)
            time.sleep(4)
            if not running():
                raise RuntimeError('新版启动失败')
        except BaseException:
            if not running():
                if TARGET.exists():
                    TARGET.rename(stage)
                previous.rename(TARGET)
            raise
    except BaseException:
        if not previous.exists():
            shutil.rmtree(folder)
        raise
    shutil.rmtree(folder)
    print('已启动新版并清理临时副本')


if __name__ == '__main__':
    if len(sys.argv) >= 3 and sys.argv[1] == '--verify-only':
        verify(Path(sys.argv[2]))
        print('IDENTITY_OK')
    else:
        install(Path(sys.argv[1]))
