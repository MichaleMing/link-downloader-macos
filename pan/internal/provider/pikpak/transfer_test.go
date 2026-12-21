package pikpak

import (
	"context"
	"crypto/sha1"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"pandl/internal/account"
	"pandl/internal/engine"
	"path/filepath"
	"testing"
	"time"
)

type localProtector struct{}

func (localProtector) Protect(b []byte) ([]byte, error)   { return b, nil }
func (localProtector) Unprotect(b []byte) ([]byte, error) { return b, nil }

func TestTemporaryTransfer(t *testing.T) {
	for _, mode := range []string{"complete", "async", "old", "ambiguous", "quota", "corrupt", "account", "disabled", "changed", "lost", "interrupt", "late416"} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			part := sha1.Sum([]byte("abc"))
			hash := fmt.Sprintf("%x", sha1.Sum(part[:]))
			copies, trash, reads := 0, 0, 0
			var saved json.RawMessage
			ctx := engine.WithSourcePersister(context.Background(), func(b json.RawMessage) error { saved = b; return nil })
			p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
				if r.URL.Path == "/v1/shield/captcha/init" {
					return reply(`{"captcha_token":"ok"}`)
				}
				if r.URL.Path == "/drive/v1/share/file_info" {
					extra := ""
					if mode == "late416" {
						extra = `,"web_content_link":"https://cdn.example.org/partial"`
					}
					return reply(fmt.Sprintf(`{"id":"orig","hash":"%s","kind":"drive#file","size":"3"%s}`, hash, extra))
				}
				if r.URL.Host == "cdn.example.org" {
					if r.Header.Get("Authorization") != "" {
						t.Fatal("auth leaked")
					}
					if r.URL.Path == "/partial" {
						v := reply("")
						v.StatusCode = 416
						return v
					}
					v := reply("abc")
					v.ContentLength = 3
					return v
				}
				if r.Header.Get("Authorization") != "Bearer test" {
					t.Fatal("missing account")
				}
				switch r.URL.Path {
				case "/drive/v1/about":
					n := 100
					if mode == "quota" {
						n = 2
					}
					v := reply(fmt.Sprintf(`{"quota":{"limit":"%d","usage":"0"}}`, n))
					v.Header.Set("Date", "Sun, 20 Dec 2026 01:00:00 GMT")
					return v
				case "/drive/v1/share/restore":
					copies++
					if len(saved) == 0 {
						t.Fatal("missing durable intent")
					}
					var data struct {
						IDs []string `json:"file_ids"`
					}
					json.NewDecoder(r.Body).Decode(&data)
					if len(data.IDs) != 1 || data.IDs[0] != "orig" {
						t.Fatal("not one file")
					}
					if mode == "lost" {
						return reply("")
					}
					if mode == "ambiguous" {
						return reply(`{"restore_status":"RESTORE_COMPLETE","params":{"trace_file_ids":"{}"}}`)
					}
					if mode == "async" {
						return reply(`{"restore_status":"RESTORE_START","restore_task_id":"job"}`)
					}
					return reply(`{"restore_status":"RESTORE_COMPLETE","params":{"trace_file_ids":"{\"orig\":\"copy\"}"}}`)
				case "/drive/v1/tasks/job":
					return reply(`{"id":"job","phase":"PHASE_TYPE_COMPLETE","params":{"trace_file_ids":"{\"orig\":\"copy\"}"}}`)
				case "/drive/v1/files/copy":
					reads++
					created := "2026-12-20T01:00:01Z"
					if mode == "old" {
						created = "2026-12-19T01:00:01Z"
					}
					digest := hash
					if mode == "changed" && reads >= 3 {
						digest = "changed"
					}
					return reply(fmt.Sprintf(`{"id":"copy","kind":"drive#file","created_time":"%s","size":"3","hash":"%s","web_content_link":"https://cdn.example.org/full"}`, created, digest))
				case "/drive/v1/files:batchTrash":
					trash++
					b, _ := io.ReadAll(r.Body)
					if string(b) != `{"ids":["copy"]}` {
						t.Fatal("wrong trash id")
					}
					return reply("{}")
				}
				t.Fatalf("unexpected %s", r.URL.Path)
				return nil
			})})
			p.SettingsPath = filepath.Join(dir, "config.json")
			p.Protector = localProtector{}
			p.Accounts, _ = account.Open(filepath.Join(dir, "accounts"), p.Protector)
			a := account.Account{Provider: "pikpak", UID: "owner", Cookies: map[string]string{"device": "dev"}, Token: "test", ExpiresAt: time.Now().Unix() + 500}
			if e := p.Accounts.Put(a); e != nil {
				t.Fatal(e)
			}
			if mode != "disabled" {
				os.WriteFile(p.SettingsPath, []byte(`{"pikpak_auto":true}`), 0600)
			}
			raw := json.RawMessage(`{"File":"orig","Share":"share","Size":3}`)
			src, e := p.Resolve(ctx, raw, false)
			if mode == "late416" {
				if e != nil {
					t.Fatal(e)
				}
				_, err := src.Open(ctx, 0, 3)
				src, e = p.Resolve(ctx, src.RetrySource(err), false)
			}
			switch mode {
			case "quota", "disabled":
				if e == nil || copies != 0 || trash != 0 {
					t.Fatal("should stop before restore")
				}
				return
			case "old", "ambiguous", "lost":
				if e == nil {
					t.Fatal("unexpected transfer")
				}
				if _, e = p.Resolve(ctx, saved, false); e == nil || copies != 1 || trash != 0 {
					t.Fatal("duplicate restore")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			src, e = p.Resolve(ctx, saved, true)
			if e != nil || copies != 1 || trash != 0 {
				t.Fatal("resume", e)
			}
			stream, e := src.Open(ctx, 0, 3)
			if e != nil {
				t.Fatal(e)
			}
			data, _ := io.ReadAll(stream)
			stream.Close()
			path := filepath.Join(dir, "final")
			if mode == "corrupt" {
				data[1] = 'x'
			}
			os.WriteFile(path, data, 0600)
			e = src.Verify(ctx, path)
			if mode == "corrupt" {
				if e == nil || src.AfterVerified(ctx, path) == nil || trash != 0 {
					t.Fatal("corrupt")
				}
				return
			}
			if e != nil {
				t.Fatal(e)
			}
			if mode == "account" {
				a.UID = "other"
				p.Accounts.Put(a)
			}
			if mode == "interrupt" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			e = src.AfterVerified(ctx, path)
			if mode == "account" || mode == "changed" || mode == "interrupt" {
				if e == nil || trash != 0 {
					t.Fatal("unsafe cleanup")
				}
				return
			}
			if e != nil || trash != 1 {
				t.Fatal("cleanup", e)
			}
		})
	}
}

func TestAccountRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "account.dat")
	ctx := context.Background()
	for _, mode := range []string{"expiry", "early"} {
		refresh := 0
		c := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
			switch r.URL.Path {
			case "/v1/auth/device/code":
				return reply(`{"device_code":"device","verification_uri_complete":"https://mypikpak.com/","expires_in":120}`)
			case "/v1/auth/token":
				var data map[string]string
				json.NewDecoder(r.Body).Decode(&data)
				if data["device_code"] == "device" {
					return reply(`{"access_token":"first","refresh_token":"keep","expires_in":300,"sub":"owner"}`)
				}
				refresh++
				if data["refresh_token"] != "keep" || data["grant_type"] != "refresh_token" {
					t.Fatal("wrong grant")
				}
				return reply(`{"access_token":"new","refresh_token":"rotated","expires_in":3600,"sub":"owner"}`)
			case "/v1/shield/captcha/init":
				return reply(`{"captcha_token":"ok"}`)
			case "/drive/v1/about":
				if mode == "early" && r.Header.Get("Authorization") == "Bearer first" {
					v := reply(`{"error":"unauthorized"}`)
					v.StatusCode = 401
					return v
				}
				if r.Header.Get("Authorization") != "Bearer new" {
					t.Fatal("wrong token")
				}
				return reply("{}")
			}
			t.Fatal("unexpected endpoint")
			return nil
		})}
		p := New(c)
		q, e := p.StartQR(ctx)
		if e != nil {
			t.Fatal(e)
		}
		p.qr.next = time.Time{}
		state, a, e := p.PollQR(ctx, q.ID)
		if e != nil || state != account.QRConfirmed {
			t.Fatal(e)
		}
		if mode == "expiry" {
			a.ExpiresAt = time.Now().Unix() + 1
		}
		store, e := account.Open(path, localProtector{})
		if e != nil {
			t.Fatal(e)
		}
		if e = store.Put(*a); e != nil {
			t.Fatal(e)
		}
		for i := 0; i < 2; i++ {
			p = New(c)
			p.Accounts, e = account.Open(path, localProtector{})
			if e != nil {
				t.Fatal(e)
			}
			if _, e = p.drive(ctx, "owner", "/about", nil); e != nil {
				t.Fatal(e)
			}
			saved, _ := p.Accounts.Get("pikpak")
			if saved.Cookies["refresh"] != "rotated" || saved.Cookies["device"] != a.Cookies["device"] || refresh != 1 {
				t.Fatal("session did not persist")
			}
		}
		old, _ := p.Accounts.Get("pikpak")
		p.Accounts.Delete("pikpak")
		if p.Accounts.ReplaceIfCurrent(old, old) {
			t.Fatal("logout undone")
		}
	}
}
