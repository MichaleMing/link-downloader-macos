import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

# pythonw / 打包后的窗口程序没有控制台，避免第三方库写入时报错
if sys.stdout is None or sys.stderr is None:
    from app.stdio import null_output
    if sys.stdout is None:
        sys.stdout = null_output()
    if sys.stderr is None:
        sys.stderr = null_output()

if getattr(sys, 'frozen', False):
    # 独立的 FFmpeg 也需要能读到 CA 信任链。系统或用户已选择的 CA 文件优先。
    if sys.platform == 'darwin' and not os.environ.get('SSL_CERT_FILE'):
        import certifi
        ca_file = certifi.where()
        if os.path.isfile(ca_file):
            os.environ['SSL_CERT_FILE'] = ca_file

    # 打包版：如果在设置里更新过解析内核，优先使用 core_update 文件夹里的新版本
    from app import core_update
    core_update.install_override()


def selftest(out_path, urls, clip_dir=None, core_action=None, download_dir=None):
    """--selftest 输出文件 链接...：不启动界面，解析链接并把清晰度列表写入文件（排查打包问题用）。"""
    import ssl
    import threading
    from app import core
    from app.config import Settings, ffmpeg_dir
    settings = Settings.load()
    from app import core_update
    store = ssl.create_default_context().cert_store_stats()
    if not store['x509_ca']:
        raise RuntimeError('HTTPS 无可用的信任证书')
    core.preload()
    lines = [f'ffmpeg: {ffmpeg_dir()}', f'yt-dlp: {core_update.current_version()}', 'HTTPS: ok']
    videos = []
    if core_action == 'check':
        version, _ = core_update.latest_version()
        lines.append(f'core available: {version}')
    elif core_action == 'install':
        core_update.update_frozen()
        lines.append(f'core pending: {core_update.pending_version()}')
    elif core_action == 'reset':
        core_update.reset_frozen()
        lines.append('core reset scheduled')
    lock = threading.Lock()
    done = threading.Semaphore(0)

    def ok(url, v):
        with lock:
            videos.append(v)
            lines.append(f'OK [{v.platform}] {v.title[:60]} | ' + ' ; '.join(o.label for o in v.options))
        done.release()

    def err(url, msg, raw):
        with lock:
            lines.append(f'FAIL {url} | {msg} | {raw[:300]}')
        done.release()

    parser = core.Parser(lambda: settings, lambda level, msg: None)
    for u in urls:
        parser.submit(u, ok, err, lambda url, subs: (lines.append(f'EXPAND {url} -> {len(subs)}'), done.release()))
    for _ in urls:
        done.acquire(timeout=300)
    output_dir = clip_dir or download_dir
    operation = 'clip' if clip_dir else 'download'
    if output_dir and not videos:
        lines.append(f'{operation}: FAIL 没有解析成功的单条视频')
    if output_dir and videos:
        from pathlib import Path
        test_video = videos[0]
        option = next((item for item in reversed(test_video.options) if item.kind == 'video'), None)
        if option is None:
            lines.append(f'{operation}: FAIL 无可下载视频格式')
        else:
            test_job = core.DownloadTask(test_video, option, output_dir, save_cover=True)
            if clip_dir:
                test_job.section = (0, min(test_video.duration or 6, 6))
            else:
                settings.burn_danmaku = False
            test_job.save_subs = False
            settings.keep_original = True
            finished = threading.Event()
            terminals = (core.DONE, core.EXISTS, core.FAILED, core.CANCELED)
            downloads = core.DownloadManager(
                lambda: settings, lambda task: finished.set() if task.status in terminals else None,
                lambda level, message: None,
            )
            downloads.add(test_job)
            if not finished.wait(timeout=90):
                downloads.cancel(test_job)
                lines.append(f'{operation}: FAIL 测试下载超时')
            elif test_job.status in (core.DONE, core.EXISTS) and Path(test_job.filepath).is_file():
                lines.append(f'{operation}: OK {test_job.filepath}')
            else:
                lines.append(f'{operation}: FAIL {test_job.error} {test_job.error_raw[:240]}')
    # 解析 YouTube 时如果电脑上没有 JS 运行时，会先把 Deno 下载到数据目录：放在解析之后再看
    lines.insert(1, f'js runtimes: {core._js_runtimes()}')
    # 内置浏览器（网站登录、Cookie 刷新、资源嗅探都靠它）：无界面启动一次，通过调试端口读一遍 Cookie；再试一下登录信息的加解密
    try:
        from app import browser, proc_job, secure_store
        proc_job.install()
        if browser.available():
            lines.insert(2, f'browser: {browser.find_browser()[1]} ok, {len(browser.read_cookies())} cookies')
        else:
            lines.insert(2, 'browser: 没有找到 Edge / Chrome')
        browser.shutdown()
        blob = secure_store.protect(b'selftest')
        good = secure_store.unprotect(blob) == b'selftest' and b'selftest' not in blob
        lines.insert(3, f'secure store: {"ok" if good else "FAIL"}')
    except Exception as e:  # noqa: BLE001
        lines.insert(2, f'browser: FAIL {type(e).__name__}: {e}')
    with open(out_path, 'w', encoding='utf-8') as f:
        f.write('\n'.join(lines) + '\n')


if __name__ == '__main__':
    if len(sys.argv) > 2 and sys.argv[1] == '--selftest':
        import argparse
        args = argparse.ArgumentParser(description='链接解析下载器打包自检')
        args.add_argument('report')
        args.add_argument('urls', nargs='*')
        output = args.add_mutually_exclusive_group()
        output.add_argument('--clip-dir')
        output.add_argument('--download-dir')
        args.add_argument('--core', choices=('check', 'install', 'reset'))
        test = args.parse_intermixed_args(sys.argv[2:])
        selftest(test.report, test.urls, test.clip_dir, test.core, test.download_dir)
    else:
        from app.single_instance import SingleInstance
        instance = SingleInstance()
        try:
            if instance.primary:
                from app import logsafe
                from app.config import DATA
                logsafe.enable_crash_log(DATA)
                from app.gui import run
                run(instance)
        finally:
            instance.close()
