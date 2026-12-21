"""片段取流失败时，让 FFmpeg 用本机 HTTP 读取下载器已经能访问的直链。"""
import secrets
import threading
from contextlib import contextmanager
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


@contextmanager
def relay_clip(ydl, info, formats, impersonate_target, should_stop):
    from yt_dlp.networking import Request
    from yt_dlp.networking.exceptions import HTTPError, RequestError

    prefix = '/' + secrets.token_urlsafe(24)
    paths = [f'{prefix}/{i}' for i in range(len(formats))]
    sources = {}
    for path, stream in zip(paths, formats):
        original_headers = stream.get('http_headers') or info.get('http_headers') or {}
        headers = {k: v for k, v in original_headers.items() if k.lower() not in ('range', 'accept-encoding')}
        headers['Accept-Encoding'] = 'identity'
        target = impersonate_target(stream)
        sources[path] = (stream['url'], headers, {'impersonate': target} if target is not None else None)
    closing = threading.Event()

    class Handler(BaseHTTPRequestHandler):
        def setup(self):
            super().setup()
            self.connection.settimeout(5)

        def log_message(self, *_args):
            pass

        def serve_media(self):
            source = sources.get(self.path)
            if source is None:
                self.send_error(404)
                return
            if closing.is_set() or should_stop():
                self.send_error(503)
                return
            url, original_headers, extensions = source
            headers = dict(original_headers)
            if byte_range := self.headers.get('Range'):
                headers['Range'] = byte_range
            try:
                response = ydl.urlopen(Request(url, headers=headers, method=self.command, extensions=extensions))
            except HTTPError as error:
                error.response.close()
                self.send_error(error.status if 400 <= error.status <= 599 else 502)
                return
            except RequestError:
                self.send_error(502)
                return
            with response:
                if response.headers.get('Content-Encoding', 'identity').lower() != 'identity':
                    self.send_error(502)
                    return
                self.send_response(response.status)
                for name in ('Accept-Ranges', 'Content-Type', 'Content-Length', 'Content-Range'):
                    if value := response.headers.get(name):
                        self.send_header(name, value)
                self.end_headers()
                if self.command != 'HEAD':
                    try:
                        while not closing.is_set() and not should_stop() and (chunk := response.read(64 * 1024)):
                            self.wfile.write(chunk)
                    except (RequestError, ConnectionError, TimeoutError):
                        pass

        do_GET = do_HEAD = serve_media

    with ThreadingHTTPServer(('127.0.0.1', 0), Handler) as server:
        server.daemon_threads = False
        thread = threading.Thread(target=server.serve_forever, kwargs={'poll_interval': 0.1}, daemon=True)
        thread.start()
        try:
            streams = [dict(stream, url=f'http://127.0.0.1:{server.server_port}{path}', protocol='http',
                            http_headers={}, downloader_options={'ffmpeg_args': ['-http_proxy', '']})
                       for path, stream in zip(paths, formats)]
            yield dict(info, requested_formats=streams, http_headers={}) if info.get('requested_formats') else streams[0]
        finally:
            closing.set()
            server.shutdown()
            thread.join()
