"""macOS Carbon 全局快捷键（兼容层）。

统一实现在 app/hotkey.py（支持 Ctrl/Alt/Shift/Cmd 通用写法和多个快捷键独立登记）；
本模块保留给旧调用方，`MacHotkey` 包装为同一套 Carbon 事件处理器。
"""
from .hotkey import _MacHotkey


class MacHotkey:
    """兼容旧接口：activate 回调 + register(modifiers, vk) / unregister()。"""

    def __init__(self, activate):
        self._activate = activate
        self._emitter = _ActivateEmitter(activate)
        self._impl = _MacHotkey(self._emitter)
        self._seq = ''

    def register(self, modifiers, vk):
        if not self._impl.ok:
            return False
        seq = _seq_for(modifiers, vk)
        if not seq:
            return False
        if not self._impl.register(seq):
            return False
        self._seq = seq
        return True

    def unregister(self):
        self._impl.unregister()
        self._seq = ''


class _ActivateEmitter:
    """把旧式回调包装成 _MacHotkey 期望的 .activated.emit() 对象。"""

    class _Signal:
        def __init__(self, callback):
            self._callback = callback

        def emit(self):
            self._callback()

    def __init__(self, callback):
        self.activated = self._Signal(callback)


# 修饰键位（旧版 MacHotkey 接受的值）
_MOD_BITS = {1 << 12: 'ctrl', 1 << 11: 'alt', 1 << 9: 'shift', 1 << 8: 'win'}
_KEYS = dict(zip(
    'ASDFHGZXCVBQWERYT1234659780OUIPLJKNM',
    (0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
     21, 22, 23, 25, 26, 28, 29, 31, 32, 34, 35, 37, 38, 40, 45, 46),
    strict=True,
))
_FKEYS = (122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111)


def _seq_for(modifiers, vk):
    parts = [name for bit, name in _MOD_BITS.items() if modifiers & bit]
    if 0x70 <= vk <= 0x7B:
        key = f'F{vk - 0x70 + 1}'
    else:
        try:
            key = chr(vk).upper()
        except ValueError:
            return ''
        if key not in _KEYS:
            return ''
    if not parts:
        return ''
    return '+'.join(parts + [key])
