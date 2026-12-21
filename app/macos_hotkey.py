"""通过 macOS Carbon 注册桌面全局快捷键。"""
import ctypes

OSType = ctypes.c_uint32
EventRef = ctypes.c_void_p
Handler = ctypes.CFUNCTYPE(ctypes.c_int32, EventRef, EventRef, ctypes.c_void_p)


class EventType(ctypes.Structure):
    _fields_ = [('eventClass', OSType), ('eventKind', ctypes.c_uint32)]


class HotkeyID(ctypes.Structure):
    _fields_ = [('signature', OSType), ('id', ctypes.c_uint32)]


def four_chars(value):
    return int.from_bytes(value, 'big')


_ANSI = dict(zip(
    'ASDFHGZXCVBQWERYT1234659780OUIPLJKNM',
    (0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20,
     21, 22, 23, 25, 26, 28, 29, 31, 32, 34, 35, 37, 38, 40, 45, 46),
    strict=True,
))
_FUNCTION_KEYS = (122, 120, 99, 118, 96, 97, 98, 100, 101, 109, 103, 111)
_MODIFIERS = {0x1: 1 << 11, 0x2: 1 << 12, 0x4: 1 << 9, 0x8: 1 << 8}


class MacHotkey:
    def __init__(self, activate):
        carbon = ctypes.CDLL('/System/Library/Frameworks/Carbon.framework/Carbon')
        carbon.GetApplicationEventTarget.argtypes = []
        carbon.GetApplicationEventTarget.restype = EventRef
        carbon.InstallEventHandler.argtypes = [
            EventRef, Handler, ctypes.c_uint32, ctypes.POINTER(EventType), ctypes.c_void_p, ctypes.POINTER(EventRef)]
        carbon.RegisterEventHotKey.argtypes = [
            ctypes.c_uint32, ctypes.c_uint32, HotkeyID, EventRef, ctypes.c_uint32, ctypes.POINTER(EventRef)]
        carbon.UnregisterEventHotKey.argtypes = [EventRef]
        carbon.GetEventParameter.argtypes = [
            EventRef, OSType, OSType, ctypes.c_void_p, ctypes.c_size_t, ctypes.c_void_p, ctypes.c_void_p]
        self.carbon = carbon
        self.target = carbon.GetApplicationEventTarget()
        self.activate = activate
        self.identifier = HotkeyID(four_chars(b'Ldwn'), 1)
        self.ref = EventRef()
        self._handler = Handler(self._pressed)
        self._handler_ref = EventRef()
        pressed = EventType(four_chars(b'keyb'), 5)
        status = carbon.InstallEventHandler(
            self.target, self._handler, 1, ctypes.byref(pressed), None, ctypes.byref(self._handler_ref))
        if status:
            raise OSError(f'无法安装 macOS 快捷键处理程序（{status}）')

    def _pressed(self, _next, event, _user_data):
        hotkey = HotkeyID()
        error = self.carbon.GetEventParameter(
            event, four_chars(b'----'), four_chars(b'hkid'), None, ctypes.sizeof(hotkey), None, ctypes.byref(hotkey))
        if error or (hotkey.signature, hotkey.id) != (self.identifier.signature, self.identifier.id):
            return -9874
        self.activate()
        return 0

    def register(self, modifiers, vk):
        if 0x70 <= vk <= 0x7b:
            key = _FUNCTION_KEYS[vk - 0x70]
        else:
            key = _ANSI.get(chr(vk))
        if key is None:
            return False
        flags = sum(value for bit, value in _MODIFIERS.items() if modifiers & bit)
        status = self.carbon.RegisterEventHotKey(key, flags, self.identifier, self.target, 0, ctypes.byref(self.ref))
        return status == 0

    def unregister(self):
        if self.ref:
            self.carbon.UnregisterEventHotKey(self.ref)
            self.ref = EventRef()
