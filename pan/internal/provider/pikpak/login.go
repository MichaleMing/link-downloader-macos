package pikpak

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pandl/internal/account"
	"pandl/internal/engine"
	"pandl/internal/share"
)

const userAPI = "https://user.mypikpak.net/v1/auth/"
const driveAPI = "https://api-drive.mypikpak.net/drive/v1"

var loginRequired = engine.Permanent(errors.New("请在设置 → 网络与登录中登录 PikPak，再重试"))
var fullDrive = engine.Permanent(errors.New("PikPak 空间不足，回收站也可能占用容量，请在官网检查后重试"))

type deviceFlow struct {
	id, code      string
	next, expires time.Time
	interval      time.Duration
}
type result struct {
	file
	Error      string                             `json:"error"`
	Code       int                                `json:"error_code"`
	Device     string                             `json:"device_code"`
	URI        string                             `json:"verification_uri_complete"`
	Short      string                             `json:"short_uri_complete"`
	Interval   int                                `json:"interval"`
	TTL        int64                              `json:"expires_in"`
	Access     string                             `json:"access_token"`
	Refresh    string                             `json:"refresh_token"`
	User       string                             `json:"sub"`
	Captcha    string                             `json:"captcha_token"`
	Challenge  string                             `json:"url"`
	Restore    string                             `json:"restore_status"`
	Task       string                             `json:"restore_task_id"`
	Phase      string                             `json:"phase"`
	Quota      struct{ Limit, Usage json.Number } `json:"quota"`
	serverTime time.Time
}

// Only fixed service endpoints receive credentials. The CDN uses a separate request.
func (p *Provider) call(ctx context.Context, endpoint, device, access, captcha string, body any) (result, error) {
	var out result
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	method := "GET"
	var data []byte
	if body != nil {
		method = "POST"
		data, _ = json.Marshal(body)
	}
	req, e := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(data))
	if e != nil {
		return out, invalid
	}
	for k, v := range map[string]string{"Content-Type": "application/json", "X-Client-ID": clientID, "X-Device-ID": device, "User-Agent": agent, "Referer": "https://mypikpak.com/", "X-Captcha-Token": captcha} {
		req.Header.Set(k, v)
	}
	if access != "" {
		req.Header.Set("Authorization", "Bearer "+access)
	}
	r, e := p.client.Do(req)
	if e != nil {
		return out, errors.New("PikPak 连接失败，请检查代理或网络")
	}
	defer r.Body.Close()
	out.serverTime, _ = http.ParseTime(r.Header.Get("Date"))
	if r.StatusCode == 204 {
		return out, nil
	}
	e = json.NewDecoder(io.LimitReader(r.Body, 2<<20)).Decode(&out)
	switch {
	case strings.Contains(out.Error, "space_not_enough") || strings.Contains(out.Error, "quota"):
		return out, fullDrive
	case out.Error == "captcha_invalid" || out.Challenge != "" && endpoint == initURL:
		return out, verifyErr
	case r.StatusCode == 401 || out.Error == "invalid_grant":
		return out, loginRequired
	case e != nil || r.StatusCode >= 300 || out.Error != "" || out.Code != 0:
		return out, engine.Permanent(fmt.Errorf("PikPak 请求未完成（HTTP %d，错误码 %d）", r.StatusCode, out.Code))
	}
	return out, nil
}
func (*Provider) Provider() string { return share.PikPak }
func (*Provider) LoginToken(context.Context, string) (*account.Account, error) {
	return nil, loginRequired
}
func (p *Provider) StartQR(ctx context.Context) (account.QRCode, error) {
	p.authMu.Lock()
	defer p.authMu.Unlock()
	p.qr = deviceFlow{}
	r, e := p.call(ctx, userAPI+"device/code", p.device, "", "", map[string]string{"client_id": clientID})
	if e != nil {
		return account.QRCode{}, e
	}
	uri := r.URI
	if uri == "" || r.Device == "" || r.TTL <= 0 {
		return account.QRCode{}, invalid
	}
	var id [16]byte
	rand.Read(id[:])
	dt := time.Duration(max(2, r.Interval)) * time.Second
	p.qr = deviceFlow{hex.EncodeToString(id[:]), r.Device, time.Now().Add(dt), time.Now().Add(time.Duration(r.TTL) * time.Second), dt}
	return account.QRCode{ID: p.qr.id, Link: uri, Hint: "请在浏览器中确认授权"}, nil
}
func (p *Provider) PollQR(ctx context.Context, id string) (account.QRState, *account.Account, error) {
	p.authMu.Lock()
	defer p.authMu.Unlock()
	q := &p.qr
	if id != q.id || time.Now().After(q.expires) {
		return account.QRExpired, nil, nil
	}
	if time.Now().Before(q.next) {
		return account.QRWaiting, nil, nil
	}
	r, e := p.call(ctx, userAPI+"token", p.device, "", "", map[string]string{"client_id": clientID, "grant_type": "urn:ietf:params:oauth:grant-type:device_code", "device_code": q.code})
	if r.Error == "slow_down" {
		q.interval += 5 * time.Second
	}
	q.next = time.Now().Add(q.interval)
	switch r.Error {
	case "authorization_pending", "slow_down":
		return account.QRWaiting, nil, nil
	case "access_denied":
		return account.QRRejected, nil, nil
	case "expired_token", "invalid_grant":
		return account.QRExpired, nil, nil
	}
	if e != nil {
		return "", nil, e
	}
	if r.User == "" || r.Access == "" {
		return "", nil, invalid
	}
	*q = deviceFlow{}
	return account.QRConfirmed, &account.Account{Provider: share.PikPak, UID: r.User, Nickname: "PikPak", Token: r.Access, Cookies: map[string]string{"device": p.device, "refresh": r.Refresh}, ExpiresAt: r.expiry()}, nil
}
func (r result) expiry() int64 {
	if r.TTL > 0 {
		return time.Now().Unix() + r.TTL
	}
	if exp := account.JWTExpiry(r.Access); exp > 0 {
		return exp
	}
	return time.Now().Unix() + 1800
}

// Called with authMu held. Register before issuing a rotating refresh, and
// keep it registered through the conditional, durable account-store write.
func (p *Provider) renew(ctx context.Context, a account.Account, force bool) (account.Account, error) {
	if a.Token == "" || a.UID == "" || a.Cookies["device"] == "" {
		return a, loginRequired
	}
	if !force && a.ExpiresAt > time.Now().Unix()+45 {
		return a, nil
	}
	if a.Cookies["refresh"] == "" {
		return a, loginRequired
	}
	if err := ctx.Err(); err != nil {
		return a, err
	}
	p.renewMu.Lock()
	if p.leaving {
		p.renewMu.Unlock()
		return a, context.Canceled
	}
	renewCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 16*time.Second)
	done := make(chan struct{})
	p.pending, p.stopRenew = done, cancel
	p.renewMu.Unlock()
	defer func() {
		cancel()
		p.renewMu.Lock()
		close(done)
		p.pending, p.stopRenew = nil, nil
		p.renewMu.Unlock()
	}()
	old := a
	r, e := p.call(renewCtx, userAPI+"token", a.Cookies["device"], "", "", map[string]string{"client_id": clientID, "grant_type": "refresh_token", "refresh_token": a.Cookies["refresh"]})
	if e != nil {
		return a, e
	}
	if (r.User != "" && r.User != a.UID) || r.Access == "" {
		return a, loginRequired
	}
	if r.Refresh == "" {
		r.Refresh = a.Cookies["refresh"]
	}
	a.Cookies = map[string]string{"device": a.Cookies["device"], "refresh": r.Refresh}
	a.Token = r.Access
	a.ExpiresAt = r.expiry()
	if p.Accounts == nil || !p.Accounts.ReplaceIfCurrent(old, a) {
		return old, errors.New("PikPak 账号已切换或续登结果无法保存，请重新检查登录")
	}
	return a, nil
}
func (p *Provider) drive(ctx context.Context, owner, path string, body any) (result, error) {
	if p.Accounts == nil {
		return result{}, loginRequired
	}
	p.authMu.Lock()
	defer p.authMu.Unlock()
	old, ok := p.Accounts.Get(share.PikPak)
	if !ok || old.UID != owner {
		return result{}, loginRequired
	}
	a, e := p.renew(ctx, old, false)
	if e != nil {
		return result{}, e
	}
	device := a.Cookies["device"]
	method := "GET"
	if body != nil {
		method = "POST"
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	meta := map[string]string{"captcha_sign": signature(device, ts), "timestamp": ts, "client_version": version, "package_name": packageName, "user_id": owner}
	action, _, _ := strings.Cut(path, "?")
	c, e := p.call(ctx, initURL, device, "", "", map[string]any{"client_id": clientID, "device_id": device, "action": method + ":/drive/v1" + action, "meta": meta})
	if e != nil {
		return result{}, e
	}
	if c.Captcha == "" {
		return result{}, verifyErr
	}
	if cur, ok := p.Accounts.Get(share.PikPak); !ok || cur.Token != a.Token || cur.UID != owner {
		return result{}, loginRequired
	}
	if body != nil && !p.enabled() {
		return result{}, limited
	}
	r, err := p.call(ctx, driveAPI+path, device, a.Token, c.Captcha, body)
	// A revoked or prematurely expired access token can precede its advertised TTL.
	// Refresh only once. Never replay a mutating request automatically.
	if !errors.Is(err, loginRequired) || a.Token != old.Token || a.Cookies["refresh"] == "" {
		return r, err
	}
	renewed, e := p.renew(ctx, a, true)
	if e != nil {
		return r, e
	}
	if body != nil {
		return r, engine.Permanent(errors.New("PikPak 已续登，请重试任务"))
	}
	return p.call(ctx, driveAPI+path, device, renewed.Token, c.Captcha, nil)
}

// Leave prevents new token rotations. Normal requests are still canceled by Core.
func (p *Provider) Leave(wait time.Duration) func() {
	if p == nil {
		return func() {}
	}
	p.renewMu.Lock()
	p.leaving = true
	done, cancel := p.pending, p.stopRenew
	p.renewMu.Unlock()
	return func() {
		if done == nil {
			return
		}
		select {
		case <-done:
		case <-time.After(wait):
			cancel()
		}
	}
}

// Check always probes the account, including when the advertised TTL is valid.
func (p *Provider) Check(ctx context.Context, used account.Account) (account.Account, error) {
	p.authMu.Lock()
	defer p.authMu.Unlock()
	if p.Accounts == nil {
		return used, loginRequired
	}
	cur, ok := p.Accounts.Get(share.PikPak)
	if !ok || cur.UID != used.UID || cur.Cookies["device"] != used.Cookies["device"] {
		return used, errors.New("PikPak 账号已切换，请重新检查")
	}
	a := cur
	for attempt := 0; attempt < 2; attempt++ {
		next, err := p.renew(ctx, a, attempt > 0)
		if err != nil {
			if errors.Is(err, loginRequired) {
				p.Accounts.SetExpired(a)
				return a, account.ErrExpired
			}
			return a, err
		}
		a = next
		me, err := p.call(ctx, "https://user.mypikpak.net/v1/user/me", a.Cookies["device"], a.Token, "", nil)
		if errors.Is(err, loginRequired) {
			if attempt == 0 && a.Token == cur.Token && a.Cookies["refresh"] != "" {
				continue
			}
			p.Accounts.SetExpired(a)
			return a, account.ErrExpired
		}
		if err != nil {
			return a, err
		}
		if me.User == "" {
			return a, invalid
		}
		if me.User != a.UID {
			p.Accounts.SetExpired(a)
			return a, account.ErrExpired
		}
		if latest, ok := p.Accounts.Get(share.PikPak); !ok || latest.Token != a.Token || latest.UID != a.UID {
			return a, errors.New("PikPak 账号已切换，请重新检查")
		}
		if me.Name != "" {
			a.Nickname = me.Name
		}
		return a, nil
	}
	return a, account.ErrExpired
}
