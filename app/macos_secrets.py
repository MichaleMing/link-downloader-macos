"""macOS 钥匙串保管本应用生成的 AES 密钥。"""
import ctypes
import functools
import hashlib
import os
import secrets

from .config import DATA

_SERVICE = b'LinkDownloader'
_NOT_FOUND = -25300
_DUPLICATE = -25299


@functools.lru_cache(maxsize=1)
def key():
    security = ctypes.CDLL('/System/Library/Frameworks/Security.framework/Security')
    credentials = [ctypes.c_void_p, ctypes.c_uint32, ctypes.c_char_p, ctypes.c_uint32, ctypes.c_char_p]
    find = security.SecKeychainFindGenericPassword
    find.argtypes = credentials + [ctypes.POINTER(ctypes.c_uint32), ctypes.POINTER(ctypes.c_void_p), ctypes.c_void_p]
    find.restype = ctypes.c_int32
    add = security.SecKeychainAddGenericPassword
    add.argtypes = credentials + [ctypes.c_uint32, ctypes.c_char_p, ctypes.c_void_p]
    add.restype = ctypes.c_int32
    free = security.SecKeychainItemFreeContent
    free.argtypes = [ctypes.c_void_p, ctypes.c_void_p]
    free.restype = ctypes.c_int32

    account = hashlib.sha256(os.fsencode(os.path.realpath(DATA))).hexdigest().encode('ascii')
    query = (None, len(_SERVICE), _SERVICE, len(account), account)
    length, data = ctypes.c_uint32(), ctypes.c_void_p()
    status = find(*query, ctypes.byref(length), ctypes.byref(data), None)
    if status == _NOT_FOUND:
        generated = secrets.token_bytes(32)
        status = add(*query, len(generated), generated, None)
        if status == 0:
            return generated
        if status == _DUPLICATE:
            status = find(*query, ctypes.byref(length), ctypes.byref(data), None)
    if status != 0:
        raise OSError(f'macOS 钥匙串访问失败（{status}）')
    try:
        if length.value != 32:
            raise OSError('macOS 钥匙串中的密钥格式不对')
        return ctypes.string_at(data, length.value)
    finally:
        free(None, data)


def encrypt(value):
    from Cryptodome.Cipher import AES

    cipher = AES.new(key(), AES.MODE_GCM, nonce=secrets.token_bytes(12))
    encrypted, tag = cipher.encrypt_and_digest(value)
    return cipher.nonce + tag + encrypted


def decrypt(value):
    from Cryptodome.Cipher import AES

    if len(value) < 28:
        raise ValueError('加密数据不完整')
    cipher = AES.new(key(), AES.MODE_GCM, nonce=value[:12])
    return cipher.decrypt_and_verify(value[28:], value[12:28])
