// Package pikpak resolves public shares and optional account-backed transfers.
package pikpak

import (
	"bytes"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"pandl/internal/account"
	"pandl/internal/engine"
	"pandl/internal/share"
)

const clientID = "YUMx5nI8ZU8Ap8pm"
const version = "2.0.0"
const packageName = "mypikpak.com"
const base = "https://api-drive.mypikpak.net/drive/v1/share"
const initURL = "https://user.mypikpak.net/v1/shield/captcha/init?client_id=" + clientID
const agent = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"

type Provider struct {
	Accounts          *account.Store
	SettingsPath      string
	authMu, restoreMu sync.Mutex
	renewMu           sync.Mutex
	leaving           bool
	pending           chan struct{}
	stopRenew         context.CancelFunc
	qr                deviceFlow
	Protector         account.Protector
	DownloadClient    *http.Client
	client            *http.Client
	device            string
	mu                sync.Mutex
	token             string
}

func New(c *http.Client) *Provider {
	var id [16]byte
	rand.Read(id[:])
	api := *c
	api.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &Provider{client: &api, device: hex.EncodeToString(id[:])}
}

// Guest web protocol constants, as documented by AlistGo/alist drivers/pikpak_share
// and TeamBreakerr/gopeed-extension-pikpak. Interactive challenges stop the request.
func signature(device, ts string) string {
	value := clientID + version + packageName + device + ts
	for _, part := range []string{
		"C9qPpZLN8ucRTaTiUMWYS9cQvWOE", "+r6CQVxjzJV6LCV", "F", "pFJRC", "9WXYIDGrwTCz2OiVlgZa90qpECPD6olt",
		"/750aCr4lm/Sly/c", "RB+DT/gZCrbV", "", "CyLsf7hdkIRxRm215hl", "7xHvLi2tOYP0Y92b", "ZGTXXxu8E/MIWaEDB+Sm/",
		"1UI3", "E7fP5Pfijd+7K+t6Tg/NhuLq0eEUVChpJSkrKxpO", "ihtqpG6FMt65+Xk+tWUH2", "NhXXU9rg4XXdzo7u5o",
	} {
		sum := md5.Sum([]byte(value + part))
		value = hex.EncodeToString(sum[:])
	}
	return "1." + value
}

type file struct {
	Mime    string `json:"mime_type"`
	Created string `json:"created_time"`
	Trashed bool   `json:"trashed"`
	Hash    string `json:"hash"`
	Params  struct {
		Duration json.RawMessage `json:"duration"`
		Trace    string          `json:"trace_file_ids"`
		Share    string          `json:"original_share_id"`
		File     string          `json:"original_file_id"`
		Range    json.RawMessage `json:"anonymous_play_range"`
	} `json:"params"`
	Links map[string]struct {
		URL string `json:"url"`
	} `json:"links"`
	ID       string      `json:"id"`
	Name     string      `json:"name"`
	Kind     string      `json:"kind"`
	Size     json.Number `json:"size"`
	Modified string      `json:"modified_time"`
	Download string      `json:"web_content_link"`
	Medias   []struct {
		IsOrigin bool `json:"is_origin"`
		Link     struct {
			URL string `json:"url"`
		} `json:"link"`
	} `json:"medias"`
}
type response struct {
	file
	Error      string `json:"error"`
	Code       int    `json:"error_code"`
	Challenge  string `json:"url"`
	Token      string `json:"captcha_token"`
	Pass       string `json:"pass_code_token"`
	StatusText string `json:"share_status_text"`
	Status     string `json:"share_status"`
	Title      string `json:"title"`
	Next       string `json:"next_page_token"`
	Files      []file `json:"files"`
	Info       file   `json:"file_info"`
}

var verifyErr = engine.Permanent(errors.New("PikPak 要求网页验证，请在官网打开分享"))

func (p *Provider) request(ctx context.Context, endpoint, token string, body []byte) (response, error) {
	var data response
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, bytes.NewReader(body))
	if err != nil {
		return data, errors.New("PikPak 请求地址无效")
	}
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Client-ID", clientID)
	req.Header.Set("X-Device-ID", p.device)
	req.Header.Set("X-Captcha-Token", token)
	req.Header.Set("Referer", "https://mypikpak.com/")
	res, err := p.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return data, ctx.Err()
		}
		return data, errors.New("无法连接 PikPak，请检查网络或网盘代理设置")
	}
	defer res.Body.Close()
	err = json.NewDecoder(io.LimitReader(res.Body, 12<<20)).Decode(&data)
	switch {
	case res.StatusCode == 429 || data.Code == 10:
		return data, engine.Permanent(errors.New("PikPak 请求过于频繁，请稍后再试"))
	case data.Code == 9 || data.Error == "captcha_invalid":
		return data, verifyErr
	case data.Status == "SENSITIVE_RESOURCE":
		return data, engine.Permanent(errors.New("PikPak 未公开此分享的内容"))
	case data.Status == "PROHIBITED":
		if strings.Contains(strings.ToLower(data.StatusText), "region") {
			return data, regionErr
		}
		return data, engine.Permanent(errors.New("PikPak 限制了这个分享的访问，请在官网查看"))
	case res.StatusCode == 401 || res.StatusCode == 403:
		return data, engine.Permanent(errors.New("PikPak 未授权访问，请在官网确认登录和下载权限"))
	case res.StatusCode == 404 || data.Status == "NOT_FOUND":
		return data, share.ErrNotFound
	case data.Status == "PASS_CODE_EMPTY" || data.Status == "PASS_CODE_ERROR" || strings.Contains(strings.ToLower(data.Error), "pass_code"):
		return data, &share.PasswordError{Label: "提取码", Wrong: data.Status == "PASS_CODE_ERROR"}
	case err != nil || res.StatusCode >= 300 || data.Error != "" || data.Code != 0:
		return data, fmt.Errorf("PikPak 请求失败（HTTP %d，错误码 %d）", res.StatusCode, data.Code)
	case data.Status != "" && data.Status != "OK":
		return data, share.ErrNotFound
	}
	return data, nil
}
func (p *Provider) guest(ctx context.Context, action, old string) (string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.token != "" && p.token != old {
		return p.token, nil
	}
	ts := strconv.FormatInt(time.Now().UnixMilli(), 10)
	meta := map[string]string{"captcha_sign": signature(p.device, ts), "timestamp": ts, "client_version": version, "package_name": packageName, "user_id": ""}
	body, _ := json.Marshal(map[string]any{"client_id": clientID, "action": "GET:/drive/v1/share" + action, "device_id": p.device, "captcha_token": old, "meta": meta, "redirect_uri": "xlaccsdk01://xbase.cloud/callback?state=harbor"})
	r, err := p.request(ctx, initURL, old, body)
	if err != nil {
		return "", err
	}
	if r.Challenge != "" || r.Token == "" {
		return "", verifyErr
	}
	p.token = r.Token
	return p.token, nil
}
func (p *Provider) get(ctx context.Context, path string, q url.Values) (response, error) {
	token, err := p.guest(ctx, path, "")
	if err != nil {
		return response{}, err
	}
	endpoint := base + path + "?" + q.Encode()
	r, err := p.request(ctx, endpoint, token, nil)
	if r.Code == 9 {
		token, err = p.guest(ctx, path, token)
		if err != nil {
			return response{}, err
		}
		return p.request(ctx, endpoint, token, nil)
	}
	return r, err
}
