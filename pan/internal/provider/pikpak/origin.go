package pikpak

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"pandl/internal/engine"
	"pandl/internal/share"
)

var missingOriginal = engine.Permanent(errors.New("PikPak 未向本分享提供原文件直链"))

func canCheckOrigin(err error) bool {
	return errors.Is(err, limited) || errors.Is(err, missingOriginal)
}

func (f file) previewOnly() bool {
	ratio, err := strconv.ParseFloat(strings.Trim(string(f.Params.Range), `"`), 64)
	return err == nil && ratio > 0 && ratio < 1
}

func (p *Provider) fileInfo(ctx context.Context, sid, fid, token string) (file, error) {
	r, err := p.get(ctx, "/file_info", url.Values{"share_id": {sid}, "file_id": {fid}, "pass_code_token": {token}})
	if err != nil {
		return file{}, err
	}
	info := r.Info
	if info.ID == "" && info.Download == "" && len(info.Links) == 0 && len(info.Medias) == 0 {
		info = r.file
	}
	return info, nil
}

// Follow only explicit public references. Never forward a pass code or
// search for unrelated copies. Keep the user's original task as the anchor.
func (p *Provider) publicOrigin(ctx context.Context, t task, f file, reason error) (*engine.Source, error) {
	digest, e := hex.DecodeString(f.Hash)
	if e != nil || len(digest) != 20 || strings.Trim(f.Hash, "0") == "" || t.Size <= 0 || f.Size.String() != strconv.FormatInt(t.Size, 10) {
		return nil, reason
	}
	hash := f.Hash
	check, cancel := context.WithTimeout(ctx, 24*time.Second)
	defer cancel()
	seen := map[string]bool{t.Share: true}
	for hop := 0; hop < 3; hop++ {
		sid, fid := f.Params.Share, f.Params.File
		if seen[sid] || len(sid) > 100 || len(fid) > 100 || !publicID.MatchString(sid) || !publicID.MatchString(fid) {
			break
		}
		seen[sid] = true
		engine.ReportPhase(ctx, "核对原始公开分享")
		summary, err := p.get(check, "", url.Values{"share_id": {sid}, "pass_code": {""}, "limit": {"1"}, "thumbnail_size": {"SIZE_LARGE"}})
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil || summary.Status != "OK" || len(summary.Files) == 0 {
			var pe *share.PasswordError
			if summary.Status == "SENSITIVE_RESOURCE" || summary.Status == "PROHIBITED" || errors.As(err, &pe) {
				return nil, fmt.Errorf("%w，来源分享未公开", reason)
			}
			if errors.Is(err, share.ErrNotFound) || err == nil {
				return nil, fmt.Errorf("%w，来源分享不可用", reason)
			}
			return nil, err
		}
		f, err = p.fileInfo(check, sid, fid, "")
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if err != nil {
			return nil, err
		}
		n, e := f.Size.Int64()
		if f.ID != fid || e != nil || n != t.Size || !strings.EqualFold(hash, f.Hash) || f.Kind == "drive#folder" {
			return nil, fmt.Errorf("%w，无法核实来源文件与原文件一致", reason)
		}
		src, err := p.original(check, f, t.Size)
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !canCheckOrigin(err) {
			return src, err
		}
		reason = err
	}
	return nil, reason
}
