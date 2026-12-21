package pikpak

import (
	"context"
	"errors"
	"net/http"
	"pandl/internal/account"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func macProvider(t *testing.T, fn transport) (*Provider, account.Account, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "account")
	p := New(&http.Client{Transport: fn})
	store, err := account.Open(path, localProtector{})
	if err != nil {
		t.Fatal(err)
	}
	p.Accounts = store
	a := account.Account{Provider: "pikpak", UID: "u", Token: "a", Cookies: map[string]string{"device": "local", "refresh": "r"}, ExpiresAt: time.Now().Unix() + 500}
	if err := store.Put(a); err != nil {
		t.Fatal(err)
	}
	return p, a, path
}

func TestMacCheck(t *testing.T) {
	for _, mode := range []string{"valid", "busy", "revoked", "renew", "other"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			p, a, _ := macProvider(t, func(r *http.Request) *http.Response {
				calls++
				switch r.URL.Path {
				case "/v1/auth/token":
					if mode == "revoked" {
						return reply(`{"error":"invalid_grant"}`)
					}
					return reply(`{"access_token":"b","refresh_token":"r2","expires_in":3600,"sub":"u"}`)
				case "/v1/user/me":
					if mode == "other" {
						return reply(`{"sub":"another"}`)
					}
					if mode == "busy" {
						v := reply("{}")
						v.StatusCode = 503
						return v
					}
					if (mode == "renew" || mode == "revoked") && r.Header.Get("Authorization") == "Bearer a" {
						v := reply("{}")
						v.StatusCode = 401
						return v
					}
					return reply(`{"sub":"u","name":"qa"}`)
				}
				t.Errorf("unexpected request %s", r.URL.Path)
				return reply("{}")
			})
			got, err := p.Check(context.Background(), a)
			if calls == 0 {
				t.Fatal("no server check")
			}
			switch mode {
			case "revoked", "other":
				if !errors.Is(err, account.ErrExpired) || !p.Accounts.Expired("pikpak") {
					t.Fatal(err)
				}
			case "busy":
				if err == nil || p.Accounts.Expired("pikpak") {
					t.Fatal("temporary outage changed login")
				}
			default:
				if err != nil || got.Nickname != "qa" {
					t.Fatal(err)
				}
				if mode == "renew" && (calls != 3 || got.Token != "b") {
					t.Fatal("refresh not verified")
				}
			}
		})
	}
}
func TestMacLeave(t *testing.T) {
	for _, change := range []bool{false, true} {
		entered, release := make(chan struct{}), make(chan struct{})
		p, a, path := macProvider(t, func(r *http.Request) *http.Response {
			if r.URL.Path == "/v1/auth/token" {
				close(entered)
				select {
				case <-release:
				case <-r.Context().Done():
					return reply("{}")
				}
				return reply(`{"access_token":"b","refresh_token":"r2","expires_in":3600,"sub":"u"}`)
			}
			return reply(`{"sub":"u"}`)
		})
		a.ExpiresAt = 1
		if err := p.Accounts.Put(a); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		end := make(chan struct{})
		go func() { defer close(end); p.Check(ctx, a) }()
		select {
		case <-entered:
		case <-time.After(time.Second):
			t.Fatal("refresh not started")
		}
		wait := p.Leave(time.Second)
		cancel()
		if change {
			p.Accounts.Delete("pikpak")
		}
		close(release)
		wait()
		<-end
		store, err := account.Open(path, localProtector{})
		if err != nil {
			t.Fatal(err)
		}
		got, ok := store.Get("pikpak")
		if change && ok || !change && (!ok || got.Token != "b" || got.Cookies["refresh"] != "r2") {
			t.Fatal("unsafe refresh persistence")
		}
		if _, err := p.renew(context.Background(), a, true); !errors.Is(err, context.Canceled) {
			t.Fatal("started after exit")
		}
	}
}
func TestMacStage(t *testing.T) {
	p, _, _ := macProvider(t, func(r *http.Request) *http.Response {
		if r.URL.Path == "/v1/shield/captcha/init" {
			return reply(`{"captcha_token":"ok"}`)
		}
		if r.Method != "GET" || r.URL.Path != "/drive/v1/about" {
			t.Error("unexpected quota request")
		}
		return reply(`{"quota":{"limit":"1000","usage":"400"}}`)
	})
	s := session{p: p}
	st, err := s.Stage(context.Background())
	if err != nil || st.Free != 600 || st.Total != 1000 {
		t.Fatal(err, st.Free, st.Total)
	}
	if msg, w := st.Note([]int64{400, 300}, 1); !w || !strings.Contains(msg, "还差") || !strings.Contains(msg, "未计入") {
		t.Fatal(msg)
	}
	if _, w := st.Note([]int64{500}, 0); w {
		t.Fatal("false alarm")
	}
	p.Accounts.Delete("pikpak")
	st, _ = s.Stage(context.Background())
	if msg, _ := st.Note([]int64{100}, 0); !strings.Contains(msg, "登录") {
		t.Fatal(msg)
	}
	f := file{Mime: "video/mp4"}
	f.Params.Duration = []byte(`"120"`)
	if !f.publicMedia() {
		t.Fatal("short video")
	}
	f.Params.Duration = []byte("121")
	if f.publicMedia() {
		t.Fatal("long video")
	}
}
