package pikpak

import (
	"context"
	"errors"
	"fmt"
	"math"
	"pandl/internal/account"
	"pandl/internal/engine"
	"pandl/internal/share"
	"strconv"
	"strings"
)

// This is only an estimate. Resolve still tries the public original first.
func (f file) publicMedia() bool {
	kind, _, _ := strings.Cut(strings.ToLower(f.Mime), "/")
	if kind == "image" || kind == "audio" {
		return true
	}
	seconds, err := strconv.ParseFloat(strings.Trim(string(f.Params.Duration), "\""), 64)
	return kind == "video" && err == nil && seconds > 0 && seconds <= 120
}

func (s *session) Stage(ctx context.Context) (share.Stage, error) {
	p := s.p
	var st share.Stage
	free, total := int64(-1), int64(-1)
	var a account.Account
	var ok bool
	if p.Accounts != nil {
		a, ok = p.Accounts.Get(share.PikPak)
	}
	var err error
	if !ok || a.Token == "" || p.Accounts.Expired(share.PikPak) {
		st.Login = "请先登录 PikPak"
		if p.Accounts != nil && p.Accounts.Expired(share.PikPak) {
			st.Login = "PikPak 登录已失效，请重新登录"
		}
	} else {
		var r result
		r, err = p.drive(ctx, a.UID, "/about", nil)
		if errors.Is(err, loginRequired) {
			err = account.ErrExpired
		}
		if err == nil {
			l, e1 := r.Quota.Limit.Int64()
			u, e2 := r.Quota.Usage.Int64()
			if e1 == nil && e2 == nil && l >= 0 && u >= 0 {
				free, total = max(0, l-u), l
			} else {
				err = invalid
			}
		}
	}
	st.Free, st.Total = free, total
	login := st.Login
	st.Estimate = func(sizes []int64, folders int) (string, bool) {
		if len(sizes) == 0 && folders == 0 {
			return "", false
		}
		unknown := folders
		var sum, big int64
		for _, n := range sizes {
			if n <= 0 {
				unknown++
				continue
			}
			sum += min(n, math.MaxInt64-sum)
			big = max(big, n)
		}
		text := "优先直下原画"
		if sum > 0 {
			text += "。若直下受限，预计转存 " + engine.HumanSize(sum)
		}
		if unknown > 0 {
			text += fmt.Sprintf("（另有 %d 项未计入，展开文件夹可细算）", unknown)
		}
		if login != "" {
			return text + "。需要转存时，" + login, true
		}
		if !p.enabled() {
			text += "。自动临时转存已关闭"
		}
		if free < 0 {
			return text + "。暂时查不到网盘容量，转存前会再次检查", false
		}
		text += "。可用 " + engine.HumanSize(free) + " / 总容量 " + engine.HumanSize(total)
		if big > total {
			text += "。最大文件超过总容量"
		} else if sum > free {
			text += "。若全部转存，还差 " + engine.HumanSize(sum-free)
		}
		return text + "。校验成功后仅将本次副本移入回收站，回收站也占空间", sum > free
	}
	return st, err
}
