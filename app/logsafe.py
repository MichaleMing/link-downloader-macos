"""写日志前把敏感内容打码（A6）。

解析失败时的原始报错会整段写进日志页和 logs\\app.log，里面可能有带签名参数的下载地址、Cookie；
日志页的「复制全部」又是专门让用户发给别人反馈问题用的。所以写之前：
- 常见的签名 / 令牌 / 登录 Cookie 的值换成 ***（参数名留着，方便看是哪一类地址）；
- 请求头里的 Cookie、Authorization 整行打码；
- 用户文件夹（C:\\Users\\名字）换成 %USERPROFILE%，不暴露 Windows 用户名。
"""
import faulthandler
import logging
import re
import os


def redact(text):
    # 启动时先启用崩溃记录，此时还没选好解析内核，不能提前导入 core。
    from .core.redaction import redact as mask
    return re.sub(r'/Users/[^/\s]+', '/Users/***', mask(text))


class Formatter(logging.Formatter):
    """日志文件用的格式化器：整条记录（包括异常的调用栈）写出去之前打一遍码。"""

    def format(self, record):
        return redact(super().format(record))


_crash_file = None  # faulthandler 只记文件描述符，文件要一直保持打开


def enable_crash_log(data):
    global _crash_file
    if _crash_file is not None:
        return
    try:
        folder = os.path.join(data, 'logs')
        os.makedirs(folder, exist_ok=True)
        _crash_file = open(os.path.join(folder, 'crash.log'), 'ab', buffering=0)
        faulthandler.enable(file=_crash_file, all_threads=True)
    except (OSError, RuntimeError) as exc:
        logging.getLogger(__name__).info('无法启用崩溃日志：%s', type(exc).__name__)


def recent(path):
    """只回读当前日志末尾，避免大文件拖慢启动或把旧记录再写一遍。"""
    try:
        with open(path, 'rb') as stream:
            offset = max(0, os.fstat(stream.fileno()).st_size - 65536)
            stream.seek(offset)
            chunk = stream.read(65536)
        if offset:
            chunk = chunk.partition(b'\n')[2]
        return '\n'.join(redact(chunk.decode('utf-8', 'replace')).splitlines()[-150:])
    except OSError:
        return ''


class ViewHandler(logging.Handler):
    def __init__(self, send):
        super().__init__(logging.INFO)
        self.send = send
        self.setFormatter(Formatter('%(asctime)s %(levelname)s %(message)s', '%Y-%m-%d %H:%M:%S'))

    def emit(self, record):
        try:
            self.send(self.format(record))
        except RuntimeError:
            pass  # 窗口已销毁
