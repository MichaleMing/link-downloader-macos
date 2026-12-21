package pikpak

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"pandl/internal/fsutil"
	"pandl/internal/share"
)

// Read only the visible directory on public pages. Never use page tokens or
// media URLs. A partial public listing must never produce download tasks.
type preview struct {
	p         *Provider
	id, title string
	mu        sync.Mutex
	dirs      map[string][]share.Entry
	paths     map[string]string
}

func (s *preview) Title() string { return s.title }
func (*preview) DownloadNote() string {
	return regionErr.Error() + "。可逐层查看公开目录，每个文件夹仅显示网页的第一页，暂时无法下载。"
}
func (*preview) TaskSource(share.Entry) (json.RawMessage, error) { return nil, regionErr }

var unavailable = errors.New("PikPak 公开页面未返回此目录，请稍后重新展开")
var pageData = regexp.MustCompile(`(?s)<script [^>]*id="__NUXT_DATA__"[^>]*>(.*?)</script>`)
var publicID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type publicPage struct {
	title           string
	roots, children []share.Entry
	parent          string
	hasDetail       bool
}

func (s *preview) store(dir, prefix string, rows []share.Entry) error {
	entries := make([]share.Entry, len(rows))
	for i, e := range rows {
		if e.ID == dir {
			return unavailable
		}
		e.Path = prefix + e.Name
		if e.IsDir {
			if old, ok := s.paths[e.ID]; ok && old != e.Path {
				return unavailable
			}
		}
		entries[i] = e
	}
	for _, e := range entries {
		if e.IsDir {
			s.paths[e.ID] = e.Path
		}
	}
	s.dirs[dir] = entries
	return nil
}

func (s *preview) List(ctx context.Context, dir string) ([]share.Entry, error) {
	s.mu.Lock()
	entries, cached := s.dirs[dir]
	path, known := s.paths[dir]
	s.mu.Unlock()
	if cached {
		return entries, nil
	}
	if !known {
		return nil, unavailable
	}
	pg, err := s.p.page(ctx, s.id, dir)
	if err != nil {
		return nil, err
	}
	if !pg.hasDetail || (pg.parent != dir && len(pg.children) > 0) {
		return nil, unavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store(dir, path+"/", pg.children); err != nil {
		return nil, err
	}
	return s.dirs[dir], nil
}

func (p *Provider) preview(ctx context.Context, id, root string) (share.Session, error) {
	pg, err := p.page(ctx, id, root)
	if err != nil {
		return nil, err
	}
	s := &preview{p: p, id: id, title: pg.title, dirs: map[string][]share.Entry{}, paths: map[string]string{}}
	if root != "" {
		if !pg.hasDetail || (pg.parent != root && len(pg.children) > 0) {
			return nil, unavailable
		}
		return s, s.store("", "", pg.children)
	}
	if len(pg.roots) == 0 {
		return nil, regionErr
	}
	if err := s.store("", "", pg.roots); err != nil {
		return nil, err
	}
	if path, ok := s.paths[pg.parent]; ok && pg.hasDetail {
		if err := s.store(pg.parent, path+"/", pg.children); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func (p *Provider) page(ctx context.Context, id, dir string) (*publicPage, error) {
	if !publicID.MatchString(id) || (dir != "" && !publicID.MatchString(dir)) {
		return nil, unavailable
	}
	endpoint := "https://mypikpak.com/s/" + id
	if dir != "" {
		endpoint += "/" + dir
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", endpoint, nil)
	req.Header.Set("User-Agent", agent)
	web := *p.client
	web.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) > 3 || next.URL.Scheme != "https" || next.URL.Host != "mypikpak.com" || !strings.HasPrefix(next.URL.Path, "/s/"+id+"/") {
			return http.ErrUseLastResponse
		}
		return nil
	}
	r, err := web.Do(req)
	if err != nil {
		return nil, errors.New("连接 PikPak 分享页失败，请检查网络后重试")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil, unavailable
	}
	html, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return nil, unavailable
	}
	return parsePage(html)
}

// Nuxt embeds flat indexed values in arbitrary order. Collect root and detail
// independently, ignoring the breadcrumb response, then join by parent ID.
func parsePage(html []byte) (*publicPage, error) {
	parts := pageData.FindSubmatch(html)
	var values []json.RawMessage
	if len(parts) != 2 || json.Unmarshal(parts[1], &values) != nil {
		return nil, unavailable
	}
	type obj map[string]int
	decode := func(i int, dst any) bool { return i > 0 && i < len(values) && json.Unmarshal(values[i], dst) == nil }
	str := func(o obj, key string) string { var v string; decode(o[key], &v); return v }
	pg := &publicPage{}
	for _, v := range values {
		if len(v) == 0 || v[0] != '{' {
			continue
		}
		var o obj
		if json.Unmarshal(v, &o) != nil || str(o, "share_status") != "OK" {
			continue
		}
		var ids []int
		if !decode(o["files"], &ids) {
			continue
		}
		_, root := o["file_num"]
		if root {
			pg.title = str(o, "title")
		}
		var rows []share.Entry
		seen := map[string]bool{}
		parent := ""
		for _, idx := range ids {
			var f obj
			if !decode(idx, &f) {
				continue
			}
			id, name, kind := str(f, "id"), str(f, "name"), str(f, "kind")
			if !publicID.MatchString(id) || seen[id] || name == "" || (kind != "drive#file" && kind != "drive#folder") {
				continue
			}
			if !root {
				pid := str(f, "parent_id")
				if !publicID.MatchString(pid) || (parent != "" && parent != pid) {
					return nil, unavailable
				}
				parent = pid
			}
			seen[id] = true
			e := share.Entry{ID: id, Name: fsutil.SanitizeName(name), IsDir: kind == "drive#folder", Size: -1}
			if n, err := json.Number(str(f, "size")).Int64(); err == nil && !e.IsDir {
				e.Size = n
			}
			rows = append(rows, e)
		}
		if root {
			pg.roots = rows
			continue
		}
		_, detail := o["next_page_token"]
		if len(rows) > 0 || (detail && len(ids) == 0 && !pg.hasDetail) {
			pg.hasDetail, pg.children, pg.parent = true, rows, parent
		}
	}
	if strings.TrimSpace(pg.title) == "" {
		pg.title = "PikPak 分享"
	}
	return pg, nil
}
