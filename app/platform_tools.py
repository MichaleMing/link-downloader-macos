"""桌面系统的文件打开方式和程序查找。"""
import os
import shutil
import subprocess
import sys


def executable_name(name):
    return name + '.exe' if os.name == 'nt' else name


def system_executable(name):
    path = shutil.which(name)
    if not path and sys.platform == 'darwin':
        path = shutil.which(name, path='/opt/homebrew/bin:/usr/local/bin:/opt/local/bin')
    return path


def open_path(path):
    path = os.fspath(path)
    if os.name == 'nt':
        os.startfile(path)
        return
    target = path if path.startswith(('https://', 'http://')) else os.path.abspath(path)
    opener = '/usr/bin/open' if sys.platform == 'darwin' else 'xdg-open'
    subprocess.Popen([opener, target])


def reveal_path(path):
    if not path:
        return
    path = os.path.abspath(path)
    if os.path.isfile(path):
        if sys.platform == 'darwin':
            subprocess.Popen(['/usr/bin/open', '-R', path])
            return
        if os.name == 'nt':
            subprocess.Popen(['explorer', '/select,', os.path.normpath(path)])
            return
    folder = path if os.path.isdir(path) else os.path.dirname(path)
    while not os.path.isdir(folder) and os.path.dirname(folder) != folder:
        folder = os.path.dirname(folder)
    if os.path.isdir(folder):
        open_path(folder)
