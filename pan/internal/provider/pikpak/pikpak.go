package pikpak

import (
	"context"
	"encoding/json"
	"errors"

	"net/url"
	"strings"
	"sync"
	"time"

	"pandl/internal/engine"
	"pandl/internal/fsutil"
	"pandl/internal/share"
)

var regionErr = engine.Permanent(errors.New("PikPak 提示当前地区无法访问此分享"))
var invalid = engine.Permanent(errors.New("PikPak 返回的文件信息不完整，请重新解析"))
var secretErr = engine.Permanent(errors.New("无法读取或保存 PikPak 提取码，请重新解析"))

type session struct {
	p                      *Provider
	id, root, token, title string
	secret                 []byte
	mu                     sync.Mutex
	known                  map[string]share.Entry
	first                  []share.Entry
}

func (*Provider) ID() string          { return share.PikPak }
func (s *session) Title() string      { return s.title }
func (*session) DownloadNote() string { return "" }

func (p *Provider) pass(ctx context.Context, id, pwd string) (string, error) {
	if pwd == "" {
		return "", nil
	}
	r, err := p.get(ctx, "", url.Values{"share_id": {id}, "pass_code": {pwd}, "limit": {"100"}, "thumbnail_size": {"SIZE_LARGE"}})
	if err != nil {
		return "", err
	}
	if r.Pass == "" {
		return "", invalid
	}
	return r.Pass, nil
}

func (p *Provider) Open(ctx context.Context, l share.Link, pwd string) (share.Session, error) {
	id, root, _ := strings.Cut(l.ID, "/")
	if root == "" {
		root = l.Extra["sub"]
	}
	if id == "" {
		return nil, share.ErrNotFound
	}
	token, err := p.pass(ctx, id, pwd)
	s := &session{p: p, id: id, root: root, token: token, known: make(map[string]share.Entry)}
	if err == nil {
		s.first, err = s.readDir(ctx, root, "")
	}
	if err == regionErr && pwd == "" {
		return p.preview(ctx, id, root)
	}
	if err != nil {
		var pe *share.PasswordError
		if errors.As(err, &pe) {
			return nil, &share.PasswordError{Label: "提取码", Wrong: pwd != ""}
		}
		return nil, err
	}
	if pwd != "" {
		if p.Protector == nil {
			return nil, secretErr
		}
		s.secret, err = p.Protector.Protect([]byte(pwd))
		if err != nil {
			return nil, secretErr
		}
	}
	if s.title == "" && len(s.first) == 1 {
		s.title = s.first[0].Name
	}
	if s.title == "" {
		s.title = "PikPak 分享"
	}
	return s, nil
}

func (s *session) List(ctx context.Context, dir string) ([]share.Entry, error) {
	if dir == "" {
		return s.first, nil
	}
	s.mu.Lock()
	parent, ok := s.known[dir]
	s.mu.Unlock()
	if !ok || !parent.IsDir {
		return nil, invalid
	}
	return s.readDir(ctx, dir, parent.Path+"/")
}

func (s *session) readDir(ctx context.Context, parent, prefix string) ([]share.Entry, error) {
	q := url.Values{"share_id": {s.id}, "parent_id": {parent}, "pass_code_token": {s.token}, "thumbnail_size": {"SIZE_LARGE"}, "limit": {"100"}, "with_audit": {"true"}, "page_token": {""}, "filters": {`{"phase":{"eq":"PHASE_TYPE_COMPLETE"},"trashed":{"eq":false}}`}}
	seen := map[string]bool{}
	pages := map[string]bool{}
	out := []share.Entry{}
	for {
		r, err := s.p.get(ctx, "/detail", q)
		if err != nil {
			return nil, err
		}
		if r.Files == nil && r.Status != "OK" {
			return nil, invalid
		}
		if prefix == "" && s.title == "" {
			s.title = r.Title
		}
		for _, f := range r.Files {
			if seen[f.ID] {
				continue
			}
			if f.ID == "" || f.ID == parent || f.ID == s.root || f.Name == "" || (f.Kind != "drive#folder" && f.Kind != "drive#file") {
				return nil, invalid
			}
			seen[f.ID] = true
			name := fsutil.SanitizeName(f.Name)
			e := share.Entry{ID: f.ID, Name: name, IsDir: f.Kind == "drive#folder", Path: prefix + name, Size: -1}
			if !e.IsDir {
				e.NoStage = f.publicMedia()
				if size, err := f.Size.Int64(); err == nil && size >= 0 {
					e.Size = size
				}
			}
			if tm, err := time.Parse(time.RFC3339, f.Modified); err == nil {
				e.ModTime = tm.Unix()
			}
			out = append(out, e)
		}
		if r.Next == "" {
			break
		}
		if pages[r.Next] || len(pages) >= 1000 {
			return nil, invalid
		}
		if len(pages) == 0 {
			share.ReportListProgress(ctx, len(out), 0, append([]share.Entry(nil), out...))
		} else {
			share.ReportListProgress(ctx, len(out), 0, nil)
		}
		pages[r.Next] = true
		q.Set("page_token", r.Next)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, e := range out {
		if old, ok := s.known[e.ID]; ok && old.Path != e.Path {
			return nil, invalid
		}
		s.known[e.ID] = e
	}
	return out, nil
}

// Only stable identifiers and a locally encrypted password survive restarts.
type task struct {
	Share, File string
	Size        int64
	Restricted  bool   `json:",omitempty"`
	Transfer    []byte `json:",omitempty"`
	Secret      []byte `json:",omitempty"`
}

func (s *session) TaskSource(e share.Entry) (json.RawMessage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.known[e.ID]
	if !ok || f.IsDir {
		return nil, invalid
	}
	return json.Marshal(task{Share: s.id, File: f.ID, Size: f.Size, Secret: s.secret})
}

func (p *Provider) Resolve(ctx context.Context, raw json.RawMessage, refresh bool) (*engine.Source, error) {
	var t task
	if json.Unmarshal(raw, &t) != nil || t.Share == "" || t.File == "" {
		return nil, invalid
	}
	if len(t.Transfer) > 0 {
		if !p.enabled() {
			return nil, engine.Permanent(errors.New("请重新开启 PikPak 自动临时转存以继续，云端副本已保留"))
		}
		return p.temporary(ctx, t, file{}, "")
	}
	var token string
	if len(t.Secret) > 0 {
		if p.Protector == nil {
			return nil, secretErr
		}
		secret, err := p.Protector.Unprotect(t.Secret)
		if err != nil {
			return nil, secretErr
		}
		token, err = p.pass(ctx, t.Share, string(secret))
		if err != nil {
			return nil, err
		}
	}
	info, err := p.fileInfo(ctx, t.Share, t.File, token)
	if err != nil {
		return nil, err
	}
	if info.ID != "" && info.ID != t.File {
		return nil, invalid
	}
	if size, err := info.Size.Int64(); err == nil && size >= 0 {
		if t.Size >= 0 && t.Size != size {
			return nil, invalid
		}
		t.Size = size
	}
	if t.Restricted && !refresh && p.enabled() {
		return p.temporary(ctx, t, info, token)
	}
	engine.ReportPhase(ctx, "检查原文件直链")
	src, err := p.original(ctx, info, t.Size)
	if len(t.Secret) == 0 && info.ID == t.File && canCheckOrigin(err) {
		src, err = p.publicOrigin(ctx, t, info, err)
	}
	if !refresh && canCheckOrigin(err) && p.enabled() && ctx.Err() == nil {
		return p.temporary(ctx, t, info, token)
	}
	if src != nil && err == nil && !refresh {
		src.RetrySource = func(reason error) json.RawMessage {
			if !errors.Is(reason, limited) || !p.enabled() {
				return nil
			}
			t.Restricted = true
			raw, _ := json.Marshal(t)
			return raw
		}
	}
	return src, err
}

func (p *Provider) original(ctx context.Context, info file, size int64) (*engine.Source, error) {
	// A playback URL can say is_origin while only serving a preview.
	preview := info.previewOnly()
	candidates := []string{info.Download, info.Links["application/octet-stream"].URL}
	for _, m := range info.Medias {
		if m.IsOrigin && !preview {
			candidates = append(candidates, m.Link.URL)
		}
	}
	seen := map[string]bool{}
	var failure error
	for _, direct := range candidates {
		if direct == "" || seen[direct] {
			continue
		}
		seen[direct] = true
		src, err := p.source(ctx, direct, size)
		if err == nil {
			return src, nil
		}
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if failure == nil || errors.Is(err, limited) {
			failure = err
		}
	}
	if failure != nil {
		return nil, failure
	}
	if preview {
		return nil, limited
	}
	return nil, missingOriginal
}
