"""桌面系统的文件打开方式和程序查找（兼容层；实现集中在 app/sysplat.py）。"""
from . import sysplat


def executable_name(name):
    return sysplat.exe(name)


def system_executable(name):
    return sysplat.find_executable(name)


def open_path(path):
    return sysplat.open_path(path)


def reveal_path(path):
    return sysplat.reveal_path(path)
