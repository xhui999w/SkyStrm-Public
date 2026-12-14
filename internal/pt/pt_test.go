package pt

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"skystrm/internal/model"
)

func encryptCookieCloudForTest(plain []byte, uuid, password string) string {
	salt := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	h := md5.Sum([]byte(uuid + "-" + password))
	passphrase := []byte(hex.EncodeToString(h[:])[:16])

	// OpenSSL EVP_BytesToKey MD5 -> 32-byte key + 16-byte IV
	var derived []byte
	var prev []byte
	for len(derived) < 48 {
		m := md5.New()
		m.Write(prev)
		m.Write(passphrase)
		m.Write(salt)
		prev = m.Sum(nil)
		derived = append(derived, prev...)
	}
	key := derived[:32]
	iv := derived[32:48]

	pad := aes.BlockSize - (len(plain) % aes.BlockSize)
	padded := append(append([]byte(nil), plain...), bytes.Repeat([]byte{byte(pad)}, pad)...)

	block, _ := aes.NewCipher(key)
	ct := make([]byte, len(padded))
	cipher.NewCBCEncrypter(block, iv).CryptBlocks(ct, padded)

	out := append([]byte("Salted__"), salt...)
	out = append(out, ct...)
	return base64.StdEncoding.EncodeToString(out)
}

func TestFetchCookieCloudDecrypt(t *testing.T) {
	uuid := "test-uuid-1234"
	pass := "secret-pass"
	payload := map[string]any{
		"cookie_data": map[string]any{
			".hhanclub.top": []map[string]string{
				{"domain": ".hhanclub.top", "name": "c_secure_uid", "value": "12345"},
				{"domain": ".hhanclub.top", "name": "c_secure_pass", "value": "abcdef"},
			},
			"audiences.me": []map[string]string{
				{"domain": "audiences.me", "name": "c_secure_uid", "value": "999"},
			},
		},
	}
	plain, _ := json.Marshal(payload)
	enc := encryptCookieCloudForTest(plain, uuid, pass)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/get/"+uuid {
			http.NotFound(w, r)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"encrypted": enc})
	}))
	defer srv.Close()

	res, err := FetchCookieCloud(context.Background(), srv.URL, uuid, pass)
	if err != nil {
		t.Fatalf("FetchCookieCloud failed: %v", err)
	}
	if got := res["hhanclub.top"]; got != "c_secure_uid=12345; c_secure_pass=abcdef" {
		t.Fatalf("unexpected hhanclub cookie: %q", got)
	}
	if got := res["audiences.me"]; got != "c_secure_uid=999" {
		t.Fatalf("unexpected audiences cookie: %q", got)
	}
}

func TestFetchCookieCloudMergesWildcardAndHostBuckets(t *testing.T) {
	uuid := "test-merge-uuid"
	pass := "secret-pass"
	payload := map[string]any{
		"cookie_data": map[string]any{
			".hdsky.me": []map[string]any{
				{"domain": ".hdsky.me", "name": "cf_clearance", "value": "cf123"},
				{"domain": ".hdsky.me", "name": "c_secure_uid", "value": "old_uid"},
				{"domain": ".hdsky.me", "name": "expired_ck", "value": "dead", "expirationDate": 1000},
			},
			"hdsky.me": []map[string]any{
				{"domain": "hdsky.me", "name": "c_secure_uid", "value": "real_uid"},
				{"domain": "hdsky.me", "name": "c_secure_pass", "value": "real_pass"},
			},
		},
	}
	plain, _ := json.Marshal(payload)
	enc := encryptCookieCloudForTest(plain, uuid, pass)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{"encrypted": enc})
	}))
	defer srv.Close()

	res, err := FetchCookieCloud(context.Background(), srv.URL, uuid, pass)
	if err != nil {
		t.Fatalf("FetchCookieCloud failed: %v", err)
	}
	got := res["hdsky.me"]
	if got != "cf_clearance=cf123; c_secure_uid=real_uid; c_secure_pass=real_pass" {
		t.Fatalf("expected merged wildcard+host cookie without expired item, got %q", got)
	}
}

func TestComputeTorrentInfoHash(t *testing.T) {
	infoDict := []byte("d6:lengthi12345e4:name9:movie.mkv12:piece lengthi262144e6:pieces20:12345678901234567890e")
	torrent := append([]byte("d8:announce24:https://tracker.test/ann4:info"), infoDict...)
	torrent = append(torrent, 'e')

	got, err := ComputeTorrentInfoHash(torrent)
	if err != nil {
		t.Fatalf("ComputeTorrentInfoHash failed: %v", err)
	}
	sum := sha1.Sum(infoDict)
	want := hex.EncodeToString(sum[:])
	if got != want {
		t.Fatalf("infohash mismatch: got %s want %s", got, want)
	}
}

func TestParseNexusPHPCheckinResponse(t *testing.T) {
	st, msg := ParseNexusPHPCheckinResponse(200, "https://hhanclub.top/attendance.php", "<html><body><h2>签到成功</h2><p>这是您的第 15 次签到，获得魔力值 88</p></body></html>")
	if st != "ok" || msg == "" {
		t.Fatalf("expected ok, got %q (%q)", st, msg)
	}

	st, _ = ParseNexusPHPCheckinResponse(200, "https://audiences.me/attendance.php", "<div>您今天已经签到过了，请勿重复签到</div>")
	if st != "already" {
		t.Fatalf("expected already, got %q", st)
	}

	st, _ = ParseNexusPHPCheckinResponse(200, "https://pterclub.com/attendance-ajax.php", `{"status":"1","message":"签到成功，获得 50 猫粮"}`)
	if st != "ok" {
		t.Fatalf("expected ok for ajax json, got %q", st)
	}

	st, _ = ParseNexusPHPCheckinResponse(200, "https://hhanclub.top/login.php?returnto=attendance.php", "<html>login</html>")
	if st != "failed" {
		t.Fatalf("expected failed on login redirect, got %q", st)
	}
}

func TestParseNexusPHPSearchHTML(t *testing.T) {
	site := &model.PTSite{
		ID:      7,
		Name:    "憨憨 (HHClub)",
		Domain:  "hhanclub.top",
		BaseURL: "https://hhanclub.top",
	}
	sampleHTML := `
	<table class="torrents">
		<tr>
			<td class="rowfollow">
				<table class="torrentname"><tr><td class="embedded">
					<a title="Dune.Part.Two.2024.2160p.WEB-DL.DDP5.1.Atmos-HHWEB" href="details.php?id=98765&amp;hit=1"><b>Dune.Part.Two.2024</b></a>
					<img class="pro_free2up" alt="2X Free" />
					<br />沙丘2 / 2024 / 4K 杜比视界 中英双字
				</td><td class="embedded"><a href="download.php?id=98765">DL</a></td></tr></table>
			</td>
			<td class="rowfollow"><span title="2026-12-06 20:30:00">1天前</span></td>
			<td class="rowfollow">24.65 GB</td>
			<td class="rowfollow"><a href="details.php?id=98765#seeders">182</a></td>
			<td class="rowfollow"><a href="details.php?id=98765#leechers">14</a></td>
		</tr>
		<tr>
			<td class="rowfollow">
				<table class="torrentname"><tr><td class="embedded">
					<a title="Dune.2021.2160p.UHD.BluRay.REMUX" href="details.php?id=12345&amp;hit=1"><b>Dune.2021</b></a>
					<img class="pro_free" alt="Free" />
					<br />沙丘1 / 2021 / 4K 原盘
				</td><td class="embedded"><a href="download.php?id=12345">DL</a></td></tr></table>
			</td>
			<td class="rowfollow"><span title="2026-12-05 18:00:00">2天前</span></td>
			<td class="rowfollow">58.10 GB</td>
			<td class="rowfollow"><a href="details.php?id=12345#seeders">95</a></td>
			<td class="rowfollow"><a href="details.php?id=12345#leechers">6</a></td>
		</tr>
	</table>`

	items := ParseNexusPHPSearchHTML(site, sampleHTML)
	if len(items) != 2 {
		t.Fatalf("expected 2 results across nested torrentname tables, got %d", len(items))
	}
	it := items[0]
	if it.TorrentID != "98765" || it.Promo != "2xFree" || it.Seeders != 182 || it.Leechers != 14 {
		t.Fatalf("unexpected parsed fields: %+v", it)
	}
	if it.DownloadURL != "https://hhanclub.top/download.php?id=98765" {
		t.Fatalf("unexpected download url: %s", it.DownloadURL)
	}
	if it.SizeBytes <= 24*1024*1024*1024 {
		t.Fatalf("unexpected size bytes: %d", it.SizeBytes)
	}
	if it.Subtitle == "" {
		t.Fatalf("expected non-empty subtitle")
	}
}

func TestParseMTeamSearchJSON(t *testing.T) {
	site := &model.PTSite{
		ID:       1,
		Name:     "M-Team (馒头)",
		Domain:   "kp.m-team.cc",
		BaseURL:  "https://kp.m-team.cc",
		SiteType: "mteam",
	}
	raw := []byte(`{
		"code": "0",
		"message": "SUCCESS",
		"data": {
			"data": [
				{
					"id": "881234",
					"name": "Inception.2010.2160p.UHD.BluRay.REMUX",
					"smallDescr": "盗梦空间 4K 原盘 中字",
					"size": "64424509440",
					"createdDate": "2026-12-01 12:00:00",
					"status": {"seeders": "42", "leechers": "3", "discount": "FREE"}
				}
			]
		}
	}`)
	items, err := ParseMTeamSearchJSON(site, raw)
	if err != nil {
		t.Fatalf("ParseMTeamSearchJSON failed: %v", err)
	}
	if len(items) != 1 {
		t.Fatalf("expected 1 item, got %d", len(items))
	}
	if items[0].DownloadURL != "mteam://881234" || items[0].Promo != "Free" || items[0].Seeders != 42 {
		t.Fatalf("unexpected item: %+v", items[0])
	}
}

func TestMapLocalPathAndPresetMatch(t *testing.T) {
	if got := MapLocalPath("/downloads/movies/a.mkv", "/downloads", "/mnt/qb"); got != "/mnt/qb/movies/a.mkv" {
		t.Fatalf("unexpected mapped path: %s", got)
	}
	if got := MapLocalPath("/downloads/a.mkv", "/downloads", "/downloads"); got != "/downloads/a.mkv" {
		t.Fatalf("unexpected identity mapped path: %s", got)
	}
	if p, ok := MatchPresetByDomain(".kp.m-team.cc"); !ok || p.Key != "mteam" {
		t.Fatalf("expected mteam preset match, got %v %v", p, ok)
	}
	if p, ok := MatchPresetByDomain("www.hhanclub.top"); !ok || p.Key != "hhclub" {
		t.Fatalf("expected hhclub preset match, got %v %v", p, ok)
	}
}

func TestParseNexusPHPSearchHTML_IgnoresUserdetailsHeaderOnZeroResults(t *testing.T) {
	site := &model.PTSite{
		ID:      2,
		Name:    "憨憨 (HHClub)",
		Domain:  "hhanclub.net",
		BaseURL: "https://hhanclub.net",
	}
	zeroResultHTML := `<html><body>
	<table id="info_block"><tr><td>欢迎回来, <a href="userdetails.php?id=54321"><b>your-username</b></a> 分享率: 4.195 上传量: 68.059 TB 下载量: 16.224 TB</td></tr></table>
	<h2>没有找到匹配的种子！请用准确的关键字重试。</h2>
	</body></html>`
	items := ParseNexusPHPSearchHTML(site, zeroResultHTML)
	if len(items) != 0 {
		t.Fatalf("expected 0 items on zero-result page with userdetails.php link, got %d: %+v", len(items), items)
	}
}
