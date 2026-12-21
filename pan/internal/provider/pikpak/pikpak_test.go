package pikpak

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pandl/internal/engine"
	"pandl/internal/share"
)

type transport func(*http.Request) *http.Response

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
func reply(body string) *http.Response {
	return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

type testProtector struct{}

func (testProtector) Protect(x []byte) ([]byte, error) { return []byte("sealed"), nil }
func (testProtector) Unprotect(x []byte) ([]byte, error) {
	if string(x) != "sealed" {
		return nil, invalid
	}
	return []byte("0abc"), nil
}

func TestShareDownload(t *testing.T) {
	const payload = "Hello, PikPak!"
	var infoCount int
	c := &http.Client{Transport: transport(func(r *http.Request) *http.Response {
		q := r.URL.Query()
		if r.URL.Host == "cdn.example.org" {
			if r.Header.Get("X-Captcha-Token") != "" || r.Header.Get("Referer") == "" {
				t.Error("incorrect CDN headers")
			}
			w := httptest.NewRecorder()
			http.ServeContent(w, r, "data.txt", time.Time{}, strings.NewReader(payload))
			return w.Result()
		}
		if r.URL.Path == "/v1/shield/captcha/init" {
			return reply(`{"captcha_token":"guest"}`)
		}
		if r.Header.Get("X-Captcha-Token") != "guest" || q.Get("share_id") != "id" {
			t.Error("bad API request")
		}
		switch r.URL.Path {
		case "/drive/v1/share":
			if q.Get("pass_code") != "0abc" {
				return reply(`{"share_status":"PASS_CODE_ERROR"}`)
			}
			return reply(`{"share_status":"OK","pass_code_token":"accepted"}`)
		case "/drive/v1/share/detail":
			if q.Get("pass_code_token") != "accepted" {
				return reply(`{"share_status":"PASS_CODE_EMPTY"}`)
			}
			if q.Get("parent_id") == "dir" {
				return reply(`{"files":[{"id":"child","kind":"drive#file","name":"data.txt","size":"14"}]}`)
			}
			if q.Get("page_token") == "next" {
				return reply(`{"files":[{"id":"dir","name":"docs","kind":"drive#folder"},{"id":"extra","kind":"drive#file","name":"x","size":2}]}`)
			}
			return reply(`{"files":[{"id":"dir","name":"docs","kind":"drive#folder"}],"next_page_token":"next"}`)
		case "/drive/v1/share/file_info":
			if q.Get("pass_code_token") != "accepted" || q.Get("file_id") != "child" {
				t.Error("missing authorization")
			}
			infoCount++
			return reply(`{"file_info":{"id":"child","web_content_link":"https://cdn.example.org/file","size":"14"}}`)
		}
		t.Error("unexpected request")
		return reply("{}")
	})}
	p := New(c)
	p.Protector = testProtector{}
	ctx := context.Background()
	link := share.Link{ID: "id"}
	for _, pw := range []string{"", "bad"} {
		_, err := p.Open(ctx, link, pw)
		var pe *share.PasswordError
		if !errors.As(err, &pe) || pe.Wrong != (pw != "") {
			t.Fatal(err)
		}
	}
	s, err := p.Open(ctx, link, "0abc")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.List(ctx, "")
	if err != nil || len(root) != 2 {
		t.Fatal(root, err)
	}
	entries, err := s.List(ctx, "dir")
	if err != nil || len(entries) != 1 || entries[0].Path != "docs/data.txt" {
		t.Fatal(entries, err)
	}
	raw, err := s.TaskSource(entries[0])
	if err != nil || bytes.Contains(raw, []byte("0abc")) || bytes.Contains(raw, []byte("accepted")) || bytes.Contains(raw, []byte("https:")) {
		t.Fatal("unsafe task", err)
	}
	resolve := func(ctx context.Context, refresh bool) (*engine.Source, error) { return p.Resolve(ctx, raw, refresh) }
	path := filepath.Join(t.TempDir(), "data.txt")
	opts := engine.Options{Path: path, Client: c, Conns: 1}
	for _, resume := range []bool{false, true} {
		var st engine.State
		if resume {
			if err := os.WriteFile(path, []byte("Hello, -------"), 0600); err != nil {
				t.Fatal(err)
			}
			st = engine.State{Size: 14, Started: true, Segments: []engine.Segment{{Start: 0, End: 14, Done: 7}}}
		}
		if err := engine.New(opts, resolve, st).Run(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != payload {
			t.Fatal("wrong bytes", err)
		}
	}
	if _, err := resolve(ctx, true); err != nil || infoCount != 3 {
		t.Fatal("link refresh", err, infoCount)
	}
}

func TestOriginalOnly(t *testing.T) {
	for _, tc := range []struct {
		body string
		ok   bool
	}{
		{`{"medias":[{"is_origin":true,"link":{"url":"https://cdn.example.org/file"}}]}`, true},
		{`{"file_info":{"medias":[{"link":{"url":"https://cdn.example.org/preview"}}]}}`, false},
		{`{"web_content_link":"file:///tmp/not-a-download"}`, false},
		{`{"web_content_link":"https://cdn.example.org/file","size":8}`, false},
		{`{"share_status":"PROHIBITED"}`, false},
	} {
		p := New(&http.Client{Transport: transport(func(r *http.Request) *http.Response { return reply(tc.body) })})
		p.token = "guest"
		_, err := p.Resolve(context.Background(), []byte(`{"Share":"s","File":"f","Size":4}`), false)
		if (err == nil) != tc.ok {
			t.Fatal(tc.body, err)
		}
	}
}
