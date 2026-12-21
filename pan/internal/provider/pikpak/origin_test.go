package pikpak

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pandl/internal/engine"
)

func TestPublicOrigin(t *testing.T) {
	const hash = "1234567890123456789012345678901234567890"
	payload := bytes.Repeat([]byte("testdata"), 1<<18)
	for _, mode := range []string{"same", "second", "nohash", "mismatch", "wrongsize", "blocked", "password", "cycle", "primary", "range416", "otherid", "nooriginal"} {
		t.Run(mode, func(t *testing.T) {
			allowed := mode == "same" || mode == "second" || mode == "primary" || mode == "range416"
			var lookups, details int
			p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response {
				q := r.URL.Query()
				if r.Method != "GET" || q.Get("pass_code") != "" || q.Get("pass_code_token") != "" {
					t.Fatal("unexpected write or credential")
				}
				switch r.URL.Path {
				case "/drive/v1/share":
					lookups++
					if lookups > 2 {
						t.Fatal("unexpected traversal")
					}
					if mode == "blocked" {
						return reply(`{"share_status":"SENSITIVE_RESOURCE"}`)
					}
					if mode == "password" {
						return reply(`{"share_status":"PASS_CODE_EMPTY"}`)
					}
					return reply(`{"share_status":"OK","files":[{"id":"top"}]}`)
				case "/drive/v1/share/file_info":
					id := q.Get("share_id")
					if q.Get("file_id") != id+"1" {
						t.Fatal("wrong file")
					}
					if id != "a" {
						details++
					}
					if id == "a" && mode != "primary" || id == "b" && mode == "second" {
						h, ref, ratio := hash, "b", `"0.4"`
						if mode == "nohash" {
							h = ""
						}
						if mode == "cycle" {
							ref = "a"
						}
						if id == "b" {
							ref = "c"
						}
						if mode == "range416" {
							ratio = "1.0"
						}
						return reply(fmt.Sprintf(`{"file_info":{"id":"%s1","size":2097152,"hash":"%s","params":{"anonymous_play_range":%s,"original_share_id":"%s","original_file_id":"%s1"},"medias":[{"is_origin":true,"link":{"url":"https://cdn.example.org/truncated"}}]}}`, id, h, ratio, ref, ref))
					}
					h, n, url := hash, len(payload), "https://cdn.example.org/full"
					if mode == "mismatch" {
						h = strings.Repeat("1", 40)
					}
					if mode == "wrongsize" {
						n--
					}
					if mode == "otherid" {
						id = "d"
					}
					if mode == "nooriginal" {
						url = ""
					}
					return reply(fmt.Sprintf(`{"id":"%s1","size":%d,"hash":"%s","web_content_link":"%s","medias":[{"is_origin":false,"link":{"url":"https://cdn.example.org/low"}}]}`, id, n, h, url))
				case "/truncated":
					if mode != "range416" {
						t.Fatal("attempted a marked preview")
					}
					res := reply("")
					res.StatusCode = 416
					return res
				case "/full":
					if !allowed {
						t.Fatal("unverified file requested")
					}
					w := httptest.NewRecorder()
					http.ServeContent(w, r, "original.mp4", time.Time{}, bytes.NewReader(payload))
					return w.Result()
				default:
					t.Fatal("unexpected request", r.URL.Path)
					return nil
				}
			})})
			p.token = "guest"
			resolve := func(ctx context.Context, refresh bool) (*engine.Source, error) {
				return p.Resolve(ctx, []byte(`{"Share":"a","File":"a1","Size":2097152}`), refresh)
			}
			dest := filepath.Join(t.TempDir(), "movie.pandl")
			err := engine.New(engine.Options{Path: dest, Client: p.client, Conns: 2}, resolve, engine.State{}).Run(context.Background())
			got, re := os.ReadFile(dest)
			if allowed {
				if err != nil || re != nil || !bytes.Equal(got, payload) {
					t.Fatal("incomplete original", err, re)
				}
			} else if !engine.IsPermanent(err) || !os.IsNotExist(re) {
				t.Fatal("did not stop before write", err, re)
			}
			if (mode == "blocked" || mode == "password") && details != 0 {
				t.Fatal("private origin requested")
			}
			if (mode == "primary" || mode == "nohash" || mode == "cycle") && lookups != 0 {
				t.Fatal("unnecessary lookup")
			}
		})
	}
}
