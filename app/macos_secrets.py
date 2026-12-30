"""macOS 钥匙串保管本应用加密密钥（兼容层）。

2.9.2.1 版本直接在系统钥匙串里保存一份 32 字节 AES 主密钥，并用它加密登录信息
（VDS1 + AES-GCM）。当前实现统一到 app/keychain_mac.py + app/secure_store.py；
本模块保留旧接口，并让旧版加密的 VDS1 文件仍能解密。
"""
import base64
import ctypes
import hashlib
import os
import secrets
import subprocess
import sys

from . import keychain_mac

_SERVICE = b'LinkDownloader'
_NOT_FOUND = -25300
_DUPLICATE = -25299
_ACCOUNT = 'macos_secrets.key.v1'
_SECURITY = '/usr/bin/security'


def _sandbox():
    return ((os.environ.get('VD_TEST_SANDBOX') or '').strip() == '1'
            or bool((os.environ.get('APPDATA') or '').strip()))


def _legacy_account():
    try:
        from .config import DATA
    except Exception:  # noqa: BLE001
        DATA = ''
    folder = os.environ.get('VD_APP_DATA_DIR') or DATA
    return hashlib.sha256(os.fsencode(os.path.realpath(folder))).hexdigest().encode('ascii')


def _legacy_key():
    """读取 target 2.9.2.1 写入的密钥条目（不存在时返回 None，不创建）。"""
    if sys.platform != 'darwin':
        return None
    try:
        security = ctypes.CDLL('/System/Library/Frameworks/Security.framework/Security')
        credentials = [ctypes.c_void_p, ctypes.c_uint32, ctypes.c_char_p, ctypes.c_uint32, ctypes.c_char_p]
        find = security.SecKeychainFindGenericPassword
        find.argtypes = credentials + [ctypes.POINTER(ctypes.c_uint32), ctypes.POINTER(ctypes.c_void_p), ctypes.c_void_p]
        find.restype = ctypes.c_int32
        free = security.SecKeychainItemFreeContent
        free.argtypes = [ctypes.c_void_p, ctypes.c_void_p]
        free.restype = ctypes.c_int32
        account = _legacy_account()
        length, data = ctypes.c_uint32(), ctypes.c_void_p()
        status = find(None, len(_SERVICE), _SERVICE, len(account), account,
                      ctypes.byref(length), ctypes.byref(data), None)
        if status != 0:
            return None
        try:
            return ctypes.string_at(data, length.value) if length.value == 32 else None
        finally:
            free(None, data)
    except (OSError, AttributeError):
        return None


def key():
    """返回 32 字节 AES 密钥：优先沿用旧版 target 条目，其次本机 keychain 条目。

    测试沙箱不碰真实钥匙串，使用固定派生密钥；非 macOS 平台也返回 None 让调用方处理。
    """
    if sys.platform != 'darwin':
        return None
    if _sandbox():
        return hashlib.sha256(b'LinkDownloader-macos-secrets-sandbox-v1').digest()
    legacy = _legacy_key()
    if legacy:
        return legacy
    if keychain_mac.available():
        stored = keychain_mac._get(_ACCOUNT)
        if stored:
            try:
                raw = base64.b64decode(stored)
                if len(raw) == 32:
                    return raw
            except (ValueError, TypeError):
                pass
        generated = secrets.token_bytes(32)
        keychain_mac._add(_ACCOUNT, base64.b64encode(generated).decode('ascii'))
        return generated
    # 旧版 native security 命令路径
    _, account = _security_read(_ACCOUNT)
    if account:
        raw = _decode_b64(account)
        if raw and len(raw) == 32:
            return raw
    generated = secrets.token_bytes(32)
    _security_write(_ACCOUNT, base64.b64encode(generated).decode('ascii'))
    return generated


def _security_read(account):
    try:
        r = subprocess.run([_SECURITY, 'find-generic-password', '-s', 'LinkDownloader',
                            '-a', account, '-w'], capture_output=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        return False, ''
    if r.returncode != 0:
        return False, ''
    return True, (r.stdout or b'').decode('utf-8', 'replace').rstrip('\n')


def _security_write(account, value):
    try:
        subprocess.run([_SECURITY, 'add-generic-password', '-s', 'LinkDownloader',
                        '-a', account, '-w', value, '-T', _SECURITY],
                       capture_output=True, timeout=10)
    except (OSError, subprocess.SubprocessError):
        pass


def _decode_b64(text):
    try:
        return base64.b64decode(text)
    except (ValueError, TypeError):
        return None


def _aes():
    try:
        from Cryptodome.Cipher import AES
        return AES
    except ImportError:
        return None


def encrypt(value):
    """AES-256-GCM 加密：nonce(12) + tag(16) + ciphertext（与 target 2.9.2.1 格式一致）。"""
    value = bytes(value)
    k = key()
    if not k:
        raise OSError('macOS 钥匙串密钥不可用')
    aes = _aes()
    if aes is not None:
        cipher = aes.new(k, aes.MODE_GCM, nonce=secrets.token_bytes(12))
        encrypted, tag = cipher.encrypt_and_digest(value)
        return cipher.nonce + tag + encrypted
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    nonce = secrets.token_bytes(12)
    enc = AESGCM(k).encrypt(nonce, value, None)
    return nonce + enc[-16:] + enc[:-16]


def decrypt(value):
    value = bytes(value)
    if len(value) < 28:
        raise ValueError('加密数据不完整')
    k = key()
    if not k:
        raise OSError('macOS 钥匙串密钥不可用')
    nonce, tag, body = value[:12], value[12:28], value[28:]
    aes = _aes()
    if aes is not None:
        cipher = aes.new(k, aes.MODE_GCM, nonce=nonce)
        return cipher.decrypt_and_verify(body, tag)
    from cryptography.hazmat.primitives.ciphers.aead import AESGCM
    return AESGCM(k).decrypt(nonce, body + tag, None)
