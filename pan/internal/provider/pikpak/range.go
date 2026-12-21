package pikpak

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"pandl/internal/engine"
)

var limited = engine.Permanent(errors.New("PikPak 只开放部分内容，无法直下完整原文件"))
var noRange = errors.New("不支持分段")

// Check an interior byte, not just HEAD or byte zero. The original media URL
// can return the full advertised size while serving only a preview.
func (p *Provider) source(ctx context.Context, direct string, size int64) (*engine.Source, error) {
	u, err := url.Parse(direct)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || size < 0 {
		return nil, invalid
	}
	header := http.Header{"User-Agent": {agent}, "Referer": {"https://mypikpak.com/"}}
	src := &engine.Source{Client: p.DownloadClient, URL: direct, Size: size, MaxConns: 8, Header: header}
	if size == 0 {
		return src, nil
	}
	client := p.DownloadClient
	if client == nil {
		client = p.client
	}
	c := *client
	c.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		h := strings.ToLower(req.URL.Hostname())
		if len(via) > 4 || req.URL.Scheme != "https" || req.URL.User != nil || !(h == u.Hostname() || strings.HasSuffix(h, ".mypikpak.com") || strings.HasSuffix(h, ".mypikpak.net") || strings.HasSuffix(h, ".pikpakdrive.com")) {
			return http.ErrUseLastResponse
		}
		return nil
	}
	request := func(ctx context.Context, start, end int64, whole bool) (io.ReadCloser, error) {
		if start < 0 || end <= start || end > size {
			return nil, invalid
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, direct, nil)
		if err != nil {
			return nil, invalid
		}
		req.Header = header.Clone()
		if !whole {
			req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end-1))
		}
		req.Header.Set("Accept-Encoding", "identity")
		res, err := c.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, errors.New("PikPak 文件连接失败，请检查网络")
		}
		fail := func(err error) (io.ReadCloser, error) { res.Body.Close(); return nil, err }
		switch res.StatusCode {
		case 416:
			return fail(limited)
		case 206:
			var a, b, total int64
			n, e := fmt.Sscanf(res.Header.Get("Content-Range"), "bytes %d-%d/%d", &a, &b, &total)
			if e != nil || n != 3 || a != start || b < a || b >= end || total != size || (res.ContentLength >= 0 && res.ContentLength != b-a+1) {
				return fail(invalid)
			}
			if whole && b != size-1 {
				return fail(fmt.Errorf("%w（整文件请求仅返回 %.1f%%）", limited, 100*float64(b+1)/float64(size)))
			}
		case 200:
			if res.ContentLength != size {
				return fail(invalid)
			}
			if start != 0 || end != size {
				return fail(noRange)
			}
		default:
			return fail(&engine.HTTPError{Code: res.StatusCode})
		}
		if strings.HasPrefix(strings.ToLower(res.Header.Get("Content-Type")), "text/html") {
			return fail(invalid)
		}
		return res.Body, nil
	}
	src.Open = func(ctx context.Context, start, end int64) (io.ReadCloser, error) {
		body, e := request(ctx, start, end, false)
		if e == noRange {
			return nil, engine.Permanent(errors.New("PikPak 已停止支持分段，请重新检测原文件"))
		}
		return body, e
	}
	if size <= 1<<20 {
		return src, nil
	}
	check, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	pos := size - size/4 - 1
	probe, e := request(check, pos, pos+1, false)
	if e == noRange || e == limited {
		// Only use a plain GET if it supplies the entire original.
		probe, e = request(check, 0, size, true)
		if e == nil {
			src.NoRange = true
			src.MaxConns = 1
			src.Open = func(ctx context.Context, start, end int64) (io.ReadCloser, error) {
				if start != 0 || end != size {
					return nil, invalid
				}
				return request(ctx, 0, size, true)
			}
		}
	}
	if e != nil {
		return nil, e
	}
	defer probe.Close()
	var b [1]byte
	if _, err := io.ReadFull(probe, b[:]); err != nil {
		return nil, errors.New("PikPak 预检未收到完整响应")
	}
	return src, nil
}
