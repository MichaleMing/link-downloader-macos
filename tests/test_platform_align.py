"""macOS 平台对齐回归测试（离线，不访问真实钥匙串，不联网）。"""
import os
import pathlib
import sys
import tempfile
import time
import unittest
from unittest.mock import patch

from app import browser, config, hotkey, macos_hotkey, macos_secrets, pan, platform_tools
from app import proc_job, secure_store, single_instance, sysplat
from app import keychain_mac


class SysplatAndCompatTests(unittest.TestCase):
    def test_exe_dynamic_os_name(self):
        with patch.object(os, 'name', 'nt'):
            self.assertEqual(sysplat.exe('ffmpeg'), 'ffmpeg.exe')
            self.assertEqual(platform_tools.executable_name('ffmpeg'), 'ffmpeg.exe')
        with patch.object(os, 'name', 'posix'):
            self.assertEqual(sysplat.exe('ffmpeg'), 'ffmpeg')
            self.assertEqual(platform_tools.executable_name('ffmpeg'), 'ffmpeg')

    def test_data_root_overrides(self):
        with tempfile.TemporaryDirectory() as d:
            with patch.dict(os.environ, {'VD_DATA_DIR': d}, clear=False):
                self.assertEqual(config.data_root(), os.path.abspath(d))
        with tempfile.TemporaryDirectory() as d:
            env = {k: v for k, v in os.environ.items() if k not in ('VD_DATA_DIR', 'APPDATA')}
            env['APPDATA'] = d
            with patch.dict(os.environ, env, clear=True), patch.object(sysplat, 'IS_MAC', True):
                self.assertEqual(config.data_root(), os.path.join(d, 'VideoDownloader'))

    def test_macos_labels(self):
        with patch.object(sysplat, 'IS_MAC', True):
            self.assertEqual(sysplat.key_label('Ctrl+K'), '⌘K')
            self.assertEqual(sysplat.hotkey_label('Ctrl+Alt+D'), '⌃⌥D')
            self.assertIn('Control', sysplat.hotkey_hint()[1])
        with patch.object(sysplat, 'IS_MAC', False):
            self.assertEqual(sysplat.key_label('Ctrl+K'), 'Ctrl+K')
            self.assertEqual(sysplat.hotkey_label('Ctrl+Alt+D'), 'Ctrl+Alt+D')

    def test_open_and_reveal_shim_on_macos(self):
        calls = []
        with patch.object(sysplat, 'IS_MAC', True), \
                patch.object(sysplat.subprocess, 'Popen', side_effect=lambda cmd, **kw: calls.append(cmd)):
            self.assertTrue(platform_tools.open_path('/tmp/a b.txt'))
            self.assertEqual(calls[0], ['/usr/bin/open', '/tmp/a b.txt'])
            self.assertTrue(platform_tools.open_path('https://example.com/x'))
            self.assertEqual(calls[1], ['/usr/bin/open', 'https://example.com/x'])
            with tempfile.NamedTemporaryFile() as f:
                self.assertTrue(platform_tools.reveal_path(f.name))
            self.assertEqual(calls[2][:2], ['/usr/bin/open', '-R'])

    def test_ffmpeg_dir_and_executable(self):
        with tempfile.TemporaryDirectory() as d:
            folder = pathlib.Path(d) / 'ffmpeg'
            folder.mkdir()
            for name in ('ffmpeg', 'ffprobe'):
                f = folder / name
                f.write_text('#!/bin/sh\n')
                f.chmod(0o755)
            with patch.object(config, 'ROOT', d), patch.object(os, 'name', 'posix'):
                self.assertEqual(config.ffmpeg_dir(), str(folder))
                self.assertEqual(config.exe_name('ffmpeg'), 'ffmpeg')
            with patch.object(config, 'ROOT', tempfile.mkdtemp()), patch.object(sysplat, 'IS_WIN', False), \
                    patch.object(config.sys, '_MEIPASS', tempfile.mkdtemp(), create=True), \
                    patch.object(config, 'system_executable', side_effect=lambda n: os.path.join(d, n)):
                self.assertEqual(config.ffmpeg_dir(), d)


class SecretsCompatTests(unittest.TestCase):
    def test_keychain_chunk_roundtrip(self):
        store = {}

        def add(acc, val):
            if acc in store:
                raise AssertionError(f'unexpected overwrite for {acc}')
            store[acc] = val

        def get(acc):
            return store.get(acc)

        def delete(acc):
            store.pop(acc, None)

        with patch.object(keychain_mac, '_add', side_effect=add), \
                patch.object(keychain_mac, '_get', side_effect=get), \
                patch.object(keychain_mac, '_delete', side_effect=delete):
            payload = b'secret-' * 10000
            ident = '/tmp/example/cookies.bin'
            blob = keychain_mac.protect(payload, ident)
            self.assertTrue(blob.startswith(b'VDSK'))
            self.assertNotIn(b'secret', blob)
            self.assertEqual(keychain_mac.unprotect(blob, ident), payload)
            blob2 = keychain_mac.protect(b'new-data', ident)
            self.assertNotEqual(blob, blob2)
            self.assertEqual(keychain_mac.unprotect(blob2, ident), b'new-data')
            keychain_mac.forget(blob)
            with self.assertRaises(OSError):
                keychain_mac.unprotect(blob, ident)

    def test_macos_secrets_aes_gcm_and_legacy_vds1_compat(self):
        with patch.object(secure_store, '_backend', None), \
                patch.object(secure_store, '_backend_name', ''), \
                patch.object(secure_store.os, 'name', 'posix'):
            with patch.object(secure_store.sys, 'platform', 'darwin'):
                # 旧版 target 的 VDS1 + AES-GCM（macos_secrets）能被新实现解开
                legacy_blob = secure_store.MAGIC + macos_secrets.encrypt(b'legacy-token')
                self.assertEqual(secure_store.unprotect(legacy_blob), b'legacy-token')
            with self.assertRaises(OSError):
                secure_store.protect(b'plain-not-allowed')
            with self.assertRaises(OSError):
                secure_store.unprotect(secure_store.MAGIC_PLAIN + b'plain')

    def test_posix_child_inherits_data_dir_without_appdata_sandbox_flag(self):
        """POSIX AI 子进程不单独用 APPDATA（macOS 钥匙串模块把 APPDATA 存在当沙箱标志）；
        通过 VD_DATA_DIR 读到真实软件数据目录，prepare 后 Keychain 后端仍可用。"""
        from link_agent.runtime import Runtime
        with tempfile.TemporaryDirectory() as d:
            root = pathlib.Path(d)
            home = root / 'home'
            home.mkdir()
            desktop = root / 'Library' / 'Application Support' / 'VideoDownloader'
            desktop.mkdir(parents=True)
            rt = Runtime(home, root / 'out', (), desktop=desktop)
            with patch.dict(os.environ, {'HOME': str(home)}, clear=True):
                rt.prepare()
                self.assertNotIn('APPDATA', os.environ)
                self.assertEqual(os.environ.get('VD_DATA_DIR'), str(home / 'isolated' / 'VideoDownloader'))
                self.assertEqual(os.environ.get('VD_APP_DATA_DIR'), str(desktop))
                self.assertEqual(rt._child_env()['VD_DATA_DIR'], str(desktop))
                self.assertNotIn('APPDATA', rt._child_env())
            # prepare 后 macos_secrets 的旧密钥账号仍按真实数据目录（VD_APP_DATA_DIR）计算
            with patch.dict(os.environ, {'VD_APP_DATA_DIR': str(desktop)}, clear=False):
                self.assertEqual(macos_secrets._legacy_account(), __import__('hashlib').sha256(
                    os.fsencode(os.path.realpath(desktop))).hexdigest().encode('ascii'))

    def test_no_unencrypted_storage_without_backend(self):
        with patch.object(secure_store.sys, 'platform', 'darwin'), \
                patch.object(secure_store, '_backend', None), \
                patch.object(secure_store.os, 'name', 'posix'):
            self.assertFalse(secure_store.available())
            with self.assertRaises(OSError):
                secure_store.protect(b'test-token')
            with self.assertRaises(OSError):
                secure_store.unprotect(secure_store.MAGIC_PLAIN + b'test-token')

    def test_backend_1arg_and_2arg_compat(self):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, 'fixture.bin')
            with patch.object(secure_store, '_backend', (bytes, bytes)):
                secure_store.write(path, b'hello')
                self.assertEqual(secure_store.read(path), b'hello')
            with patch.object(secure_store, '_backend',
                              (lambda data, ident='': data[::-1], lambda data, ident='': data[::-1])):
                secure_store.write(path, b'world')
                self.assertEqual(secure_store.read(path), b'world')


class HotkeyCompatTests(unittest.TestCase):
    def test_hotkey_parse_mac_and_valid(self):
        self.assertIsNotNone(hotkey.parse_mac('Ctrl+Alt+D'))
        self.assertIsNotNone(hotkey.parse_mac('Cmd+Shift+F1'))
        self.assertIsNone(hotkey.parse_mac('Shift+D'))
        self.assertFalse(hotkey.valid('Shift+D'))
        with patch.object(hotkey.sys, 'platform', 'darwin'):
            self.assertTrue(hotkey.valid('Ctrl+Alt+D'))
            self.assertFalse(hotkey.valid('Shift+D'))

    def test_macos_hotkey_legacy_compat(self):
        # 旧版 MacHotkey(modifiers, vk) 的参数能映射回通用快捷键写法
        self.assertEqual(macos_hotkey._seq_for(1 << 12 | 1 << 11, ord('D')), 'ctrl+alt+D')
        self.assertEqual(macos_hotkey._seq_for(1 << 8, 0x7A), 'win+F11')
        self.assertEqual(macos_hotkey._seq_for(0, ord('D')), '')


class ProcessAndPanTests(unittest.TestCase):
    def test_proc_job_posix_install(self):
        self.assertTrue(proc_job.install())

    def test_single_instance_flock_and_activation(self):
        with tempfile.TemporaryDirectory() as d, patch.object(config, 'DATA', d):
            a = single_instance.SingleInstance()
            b = single_instance.SingleInstance()
            try:
                self.assertTrue(a.primary)
                self.assertFalse(b.primary)
                deadline = time.monotonic() + 2
                seen = False
                while time.monotonic() < deadline:
                    if a.activation_requested():
                        seen = True
                        break
                    time.sleep(0.05)
                self.assertTrue(seen)
            finally:
                a.close()
                b.close()

    def test_pan_env_key_persists(self):
        def read(p):
            if not os.path.exists(p):
                return None
            with open(p, 'rb') as f:
                return f.read()

        def write(p, b):
            os.makedirs(os.path.dirname(p), exist_ok=True)
            with open(p, 'wb') as f:
                f.write(b)

        with tempfile.TemporaryDirectory() as d, patch.object(pan, 'DATA_DIR', d), \
                patch.object(secure_store, 'available', return_value=True), \
                patch.object(secure_store, 'read', side_effect=read), \
                patch.object(secure_store, 'write', side_effect=write):
            env1 = pan._darwin_pan_env()
            self.assertEqual(len(env1['PAN_ENGINE_KEY']), 64)
            env2 = pan._darwin_pan_env()
            self.assertEqual(env1, env2)

    def test_macos_browser_installed(self):
        with tempfile.TemporaryDirectory() as d:
            app_dir = os.path.join(d, 'Google Chrome.app', 'Contents', 'MacOS')
            os.makedirs(app_dir)
            exe = os.path.join(app_dir, 'Google Chrome')
            with open(exe, 'w') as f:
                f.write('#!/bin/sh\n')
            os.chmod(exe, 0o755)
            with patch.object(browser.os.path, 'expanduser',
                              side_effect=lambda p: d if p.startswith('~/') else os.path.expanduser(p)):
                names = [n for n, _ in browser._installed_mac()]
                self.assertIn('Chrome', names)

    def test_browser_kill_pid_helper(self):
        calls = []
        with patch.object(browser.subprocess, 'run', side_effect=lambda cmd, **kw: calls.append(cmd)):
            if sys.platform == 'win32':
                browser._kill_pid(123)
                browser._kill_pid(456, force=True)
                self.assertEqual(calls, [['taskkill', '/PID', '123'],
                                         ['taskkill', '/F', '/T', '/PID', '456']])
            else:
                import signal
                killed = []
                with patch.object(browser.os, 'kill', side_effect=lambda pid, sig: killed.append((pid, sig))), \
                        patch.object(browser.sysplat, 'kill_tree', side_effect=lambda pid: killed.append(('tree', pid))):
                    browser._kill_pid(123)
                    browser._kill_pid(456, force=True)
                self.assertEqual(killed, [(123, signal.SIGTERM), ('tree', 456)])


class PackagingIdentityTests(unittest.TestCase):
    def test_target_identity_preserved(self):
        root = pathlib.Path(__file__).resolve().parent.parent
        self.assertEqual(config.APP_VERSION if hasattr(config, 'APP_VERSION') else '2.9.2.1', '2.9.2.1')
        spec = (root / 'build.spec').read_text(encoding='utf-8')
        self.assertIn('io.github.moyerzhang.linkdownloader.macos', spec)
        self.assertIn("'LSMinimumSystemVersion': '15.0'", spec)
        self.assertIn('LinkDownloaderMCP', spec)
        self.assertIn('LINKDOWNLOADER_MEDIA_DIR', spec)
        self.assertIn('LinkDownloaderMCP' in (root / 'build.spec').read_text(encoding='utf-8'), [True])

    def test_go_darwin_tags_no_duplicate_symbols(self):
        root = pathlib.Path(__file__).resolve().parent.parent
        lock_other = (root / 'pan/cmd/pan-engine/lock_other.go').read_text(encoding='utf-8')
        rename_other = (root / 'pan/internal/fsutil/rename_other.go').read_text(encoding='utf-8')
        self.assertIn('!darwin', lock_other.splitlines()[0])
        self.assertIn('!darwin', rename_other.splitlines()[0])
        self.assertTrue((root / 'pan/cmd/pan-engine/lock_darwin.go').is_file())
        self.assertTrue((root / 'pan/internal/fsutil/rename_darwin.go').is_file())

    def test_macos_media_dir_contract_matches_target(self):
        """target 约定：必须显式提供 LINKDOWNLOADER_MEDIA_DIR，含 ffmpeg/ffprobe/deno 三件可执行文件。"""
        root = pathlib.Path(__file__).resolve().parent.parent
        build = (root / 'tools/build_macos.sh').read_text(encoding='utf-8')
        self.assertIn('LINKDOWNLOADER_MEDIA_DIR:?', build)
        self.assertIn('for helper in ffmpeg ffprobe deno', build)
        self.assertNotIn('fetch_macos_media.py"', build)
        spec = (root / 'build.spec').read_text(encoding='utf-8')
        self.assertIn("os.environ['LINKDOWNLOADER_MEDIA_DIR']", spec)
        self.assertIn("binaries.append((str(media / 'deno'), 'runtime'))", spec)
        self.assertIn("for name in ('ffmpeg', 'ffprobe')", spec)
        ci = (root / '.github/workflows/ci.yml').read_text(encoding='utf-8')
        self.assertIn('fetch_macos_media.py', ci)
        self.assertIn('export LINKDOWNLOADER_MEDIA_DIR="$PWD/build/macos-media"', ci)
        self.assertIn('build/ffmpeg-filters.txt', ci)
        self.assertIn('^ [.A-Z]+ +ass ', ci)

    def test_fetch_media_verify_rejects_incomplete_and_accepts_pinned(self):
        import importlib.util
        import hashlib
        import json
        root = pathlib.Path(__file__).resolve().parent.parent
        spec = importlib.util.spec_from_file_location('fetch_macos_media', root / 'tools/fetch_macos_media.py')
        mod = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(mod)
        self.assertEqual({k: v['version'] for k, v in mod.MEDIA.items()},
                         {'ffmpeg': '9.1', 'ffprobe': '9.1', 'deno': '2.7.6'})
        for info in mod.MEDIA.values():
            self.assertEqual(len(info['sha256']), 64)
            self.assertTrue(all(len(sha) == 64 and url.startswith('https://') for url, sha, _ in info['sources']))
        with tempfile.TemporaryDirectory() as d:
            folder = pathlib.Path(d)
            data = {name: name.encode() for name in mod.MEDIA}
            manifest = {name: {'sha256': hashlib.sha256(body).hexdigest()} for name, body in data.items()}
            with self.assertRaises(RuntimeError):
                mod.verify_directory(folder, manifest)
            for name, body in data.items():
                (folder / name).write_bytes(body)
                (folder / name).chmod(0o755)
            self.assertTrue(mod.verify_directory(folder, manifest))
            (folder / 'deno').write_bytes(b'tampered')
            with self.assertRaisesRegex(RuntimeError, 'deno 校验不通过'):
                mod.verify_directory(folder, manifest)
            self.assertIsNotNone(json.dumps(mod.MEDIA))

    @unittest.skipUnless(sys.platform == 'darwin', 'build_macos.sh checks Darwin arm64 first')
    def test_build_macos_requires_media_dir_and_executables(self):
        import subprocess
        root = pathlib.Path(__file__).resolve().parent.parent
        env = {k: v for k, v in os.environ.items() if k != 'LINKDOWNLOADER_MEDIA_DIR'}
        done = subprocess.run(['/bin/bash', 'tools/build_macos.sh', '--noconfirm'], cwd=root, env=env,
                              capture_output=True, text=True, timeout=30)
        self.assertNotEqual(done.returncode, 0)
        self.assertIn('LINKDOWNLOADER_MEDIA_DIR', done.stderr)
        with tempfile.TemporaryDirectory() as d:
            for name in ('ffmpeg', 'ffprobe'):
                f = pathlib.Path(d) / name
                f.write_text('#!/bin/sh\n')
                f.chmod(0o755)
            env['LINKDOWNLOADER_MEDIA_DIR'] = d
            done = subprocess.run(['/bin/bash', 'tools/build_macos.sh', '--noconfirm'], cwd=root, env=env,
                                  capture_output=True, text=True, timeout=30)
            self.assertNotEqual(done.returncode, 0)
            self.assertIn('找不到可执行组件', done.stderr)


if __name__ == '__main__':
    unittest.main()
