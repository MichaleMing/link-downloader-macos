package share

import "testing"

func TestPikPakDetection(t *testing.T) {
	r := Detect("链接 https://mypikpak.com/s/abc-D_E?pass_code=1abc，重复 mypikpak.net/s/abc-D_E 和 https://www.mypikpak.com/s/abc-D_E/sub2 提取码：22AB")
	if len(r.Shares) != 2 || len(r.Direct) != 0 || r.Shares[0].Provider != PikPak || r.Shares[0].Pwd != "1abc" || r.Shares[0].URL != "https://mypikpak.com/s/abc-D_E" || r.Shares[1].Extra["sub"] != "sub2" || r.Shares[1].Pwd != "22AB" {
		t.Fatal(r)
	}
	if len(Detect("https://mypikpak.com.example.org/s/test").Shares) != 0 {
		t.Fatal("unrelated host")
	}
}
