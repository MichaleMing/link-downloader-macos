package pikpak

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"time"

	"pandl/internal/engine"
	"pandl/internal/share"
)

var uncertain = engine.Permanent(errors.New("无法确认本次转存副本，请在 PikPak 官网核对。已停止重复转存和清理"))

type transfer struct {
	Owner, Share, File, Hash, Copy, Job string
	Size                                int64
	Since                               int64
}

func (p *Provider) enabled() bool {
	var c struct {
		Auto bool `json:"pikpak_auto"`
	}
	data, e := os.ReadFile(p.SettingsPath)
	return e == nil && json.Unmarshal(data, &c) == nil && c.Auto
}
func (p *Provider) record(ctx context.Context, t task, x transfer) error {
	b, _ := json.Marshal(x)
	sealed, e := p.Protector.Protect(b)
	if e != nil {
		return secretErr
	}
	t.Transfer = sealed
	data, _ := json.Marshal(t)
	return engine.PersistSource(ctx, data)
}
func (p *Provider) temporary(ctx context.Context, t task, f file, pass string) (*engine.Source, error) {
	if p.Accounts == nil || p.Protector == nil {
		return nil, loginRequired
	}
	a, ok := p.Accounts.Get(share.PikPak)
	if !ok {
		return nil, loginRequired
	}
	x := transfer{Owner: a.UID, Share: t.Share, File: t.File, Hash: f.Hash, Size: t.Size}
	if len(t.Transfer) > 0 {
		data, e := p.Protector.Unprotect(t.Transfer)
		if e != nil || json.Unmarshal(data, &x) != nil || x.Share != t.Share || x.File != t.File || x.Size != t.Size {
			return nil, uncertain
		}
		if x.Owner != a.UID {
			return nil, engine.Permanent(errors.New("请登录原转存使用的 PikPak 账号后继续"))
		}
	} else if f.ID != t.File || f.Kind == "drive#folder" {
		return nil, invalid
	}
	digest, e := hex.DecodeString(x.Hash)
	if e != nil || len(digest) != 20 || strings.Trim(x.Hash, "0") == "" || x.Size <= 0 || !publicID.MatchString(x.File) || !publicID.MatchString(x.Share) {
		return nil, invalid
	}
	if x.Copy == "" {
		engine.ReportPhase(ctx, "正在核对 PikPak 空间并临时转存")
		if e := p.restore(ctx, t, &x, pass); e != nil {
			return nil, e
		}
	}
	engine.ReportPhase(ctx, "正在核对 PikPak 临时副本")
	copy, e := p.inspect(ctx, x)
	if e != nil {
		return nil, e
	}
	src, e := p.original(ctx, copy, x.Size)
	if e != nil {
		return nil, e
	}
	src.VerifyName = "GCID"
	src.Verify = x.verify
	src.AfterVerified = func(ctx context.Context, path string) error {
		if e := x.verify(ctx, path); e != nil {
			return e
		}
		if !p.enabled() {
			return uncertain
		}
		if _, e := p.inspect(ctx, x); e != nil {
			return e
		}
		_, e := p.drive(ctx, x.Owner, "/files:batchTrash", map[string]any{"ids": []string{x.Copy}})
		return e
	}
	return src, nil
}

func (p *Provider) restore(ctx context.Context, t task, x *transfer, pass string) error {
	p.restoreMu.Lock()
	defer p.restoreMu.Unlock()
	if e := ctx.Err(); e != nil {
		return e
	}
	var r result
	var e error
	if len(t.Transfer) == 0 {
		q, e := p.drive(ctx, x.Owner, "/about", nil)
		if e != nil {
			return e
		}
		limit, l := q.Quota.Limit.Int64()
		used, u := q.Quota.Usage.Int64()
		if l != nil || u != nil || used < 0 || q.serverTime.IsZero() {
			return invalid
		}
		if limit >= 0 && limit-used < x.Size {
			return fullDrive
		}
		if !p.enabled() {
			return limited
		}
		// Persist intent before POST. Lost acknowledgements must not cause duplicate copies.
		x.Since = q.serverTime.Unix()
		if e = p.record(ctx, t, *x); e != nil {
			return e
		}
		r, e = p.drive(ctx, x.Owner, "/share/restore", map[string]any{"share_id": t.Share, "file_ids": []string{t.File}, "pass_code_token": pass, "params": map[string]string{"trace_file_ids": t.File}})
		if e != nil {
			if r.Error != "" && r.Restore == "" && r.Task == "" && r.Params.Trace == "" {
				raw, _ := json.Marshal(t)
				if err := engine.PersistSource(ctx, raw); err != nil {
					return err
				}
				return e
			}
			return uncertain
		}
		if r.Restore == "RESTORE_START" && publicID.MatchString(r.Task) {
			x.Job = r.Task
			if e = p.record(ctx, t, *x); e != nil {
				return e
			}
		} else if r.Restore != "RESTORE_COMPLETE" {
			return uncertain
		}
	} else if !publicID.MatchString(x.Job) {
		return uncertain
	}
	if x.Job != "" {
		poll, cancel := context.WithTimeout(ctx, 60*time.Second)
		defer cancel()
		for {
			select {
			case <-poll.Done():
				return poll.Err()
			case <-time.After(time.Second):
			}
			r, e = p.drive(poll, x.Owner, "/tasks/"+x.Job, nil)
			if e != nil {
				return e
			}
			if r.ID != "" && r.ID != x.Job {
				return uncertain
			}
			if r.Phase == "PHASE_TYPE_ERROR" {
				return uncertain
			}
			if r.Phase == "PHASE_TYPE_COMPLETE" {
				break
			}
		}
	}
	var ids map[string]string
	if json.Unmarshal([]byte(r.Params.Trace), &ids) != nil || len(ids) != 1 || !publicID.MatchString(ids[t.File]) || ids[t.File] == t.File {
		return uncertain
	}
	x.Copy = ids[t.File]
	return p.record(ctx, t, *x)
}
func (p *Provider) inspect(ctx context.Context, x transfer) (file, error) {
	if !publicID.MatchString(x.Copy) || x.Copy == x.File || x.Since <= 0 {
		return file{}, uncertain
	}
	r, e := p.drive(ctx, x.Owner, "/files/"+x.Copy+"?usage=FETCH", nil)
	if e != nil {
		return file{}, e
	}
	n, _ := r.Size.Int64()
	created, e := time.Parse(time.RFC3339, r.Created)
	if e != nil || created.Unix() < x.Since || r.ID != x.Copy || r.Kind != "drive#file" || r.Trashed || n != x.Size || !strings.EqualFold(r.Hash, x.Hash) {
		return file{}, uncertain
	}
	return r.file, nil
}

func (x transfer) verify(ctx context.Context, path string) error {
	st, e := os.Lstat(path)
	if e != nil || !st.Mode().IsRegular() || st.Size() != x.Size {
		return engine.ErrCorrupted
	}
	f, e := os.Open(path)
	if e != nil {
		return e
	}
	defer f.Close()
	block := int64(256 << 10)
	for block < 2<<20 && block*512 < x.Size {
		block *= 2
	}
	buf := make([]byte, block)
	h := sha1.New()
	for left := x.Size; left > 0; left -= block {
		if e := ctx.Err(); e != nil {
			return e
		}
		n, e := io.ReadFull(f, buf[:min(left, block)])
		if e != nil {
			return e
		}
		part := sha1.Sum(buf[:n])
		h.Write(part[:])
	}
	end, e := os.Lstat(path)
	if e != nil || !os.SameFile(st, end) || end.Size() != x.Size || !end.ModTime().Equal(st.ModTime()) || !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), x.Hash) {
		return engine.ErrCorrupted
	}
	return ctx.Err()
}
