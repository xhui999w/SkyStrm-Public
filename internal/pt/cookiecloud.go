package pt

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"
)

type cookieCloudCookieItem struct {
	Domain         string  `json:"domain"`
	Name           string  `json:"name"`
	Value          string  `json:"value"`
	ExpirationDate float64 `json:"expirationDate"`
}

type cookieCloudPayload struct {
	CookieData       map[string][]cookieCloudCookieItem `json:"cookie_data"`
	LocalStorageData map[string]map[string]any          `json:"local_storage_data"`
	UpdateTime       string                             `json:"update_time"`
	UserAgent        string                             `json:"user_agent"`
	BrowserInfo      struct {
		UserAgent  string `json:"userAgent"`
		UserAgent2 string `json:"user_agent"`
	} `json:"browser_info"`
}

// CookieCloudSnapshot holds decrypted cookie headers by domain plus domains present in localStorage
// (used by SPA PT sites like M-Team v2 that store auth in localStorage instead of cookies).
type CookieCloudSnapshot struct {
	Cookies             map[string]string
	LocalStorageDomains map[string]bool
	UserAgent           string
}

// FetchCookieCloud downloads and decrypts CookieCloud data into map[domain]cookieHeaderString.
func FetchCookieCloud(ctx context.Context, serverURL, uuid, password string) (map[string]string, error) {
	snap, err := FetchCookieCloudSnapshot(ctx, serverURL, uuid, password)
	if err != nil {
		return nil, err
	}
	return snap.Cookies, nil
}

// FetchCookieCloudSnapshot downloads and decrypts CookieCloud cookies and localStorage domains.
func FetchCookieCloudSnapshot(ctx context.Context, serverURL, uuid, password string) (*CookieCloudSnapshot, error) {
	base := strings.TrimRight(strings.TrimSpace(serverURL), "/")
	uuid = strings.TrimSpace(uuid)
	password = strings.TrimSpace(password)
	if base == "" || uuid == "" || password == "" {
		return nil, errors.New("请先填写完整的 CookieCloud 地址、UUID 和端对端加密密码")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/get/"+uuid, nil)
	if err != nil {
		return nil, err
	}
	cli := &http.Client{Timeout: 20 * time.Second}
	resp, err := cli.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 CookieCloud 失败: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("CookieCloud 返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	var env struct {
		Encrypted string `json:"encrypted"`
	}
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, fmt.Errorf("解析 CookieCloud 响应失败: %w", err)
	}
	if strings.TrimSpace(env.Encrypted) == "" {
		return nil, errors.New("CookieCloud 返回数据为空，请确认浏览器插件已上传 Cookie")
	}

	plain, err := decryptCookieCloudAES(env.Encrypted, uuid, password)
	if err != nil {
		return nil, fmt.Errorf("解密 CookieCloud 数据失败（请核对 UUID 与密码）: %w", err)
	}

	var payload cookieCloudPayload
	if err := json.Unmarshal(plain, &payload); err != nil {
		return nil, fmt.Errorf("解析解密后的 Cookie JSON 失败: %w", err)
	}

	// Merge cookies deterministically across wildcard (.domain) and host-only (domain) buckets
	// so neither overwrites the other (e.g. .hdsky.me cf_clearance + hdsky.me c_secure_pass).
	rawDoms := make([]string, 0, len(payload.CookieData))
	for rawDom := range payload.CookieData {
		rawDoms = append(rawDoms, rawDom)
	}
	// Apply wildcard (leading ".") first, then exact host-only domain so more-specific cookies win on name conflict.
	sort.Slice(rawDoms, func(i, j int) bool {
		wi := strings.HasPrefix(strings.TrimSpace(rawDoms[i]), ".")
		wj := strings.HasPrefix(strings.TrimSpace(rawDoms[j]), ".")
		if wi != wj {
			return wi
		}
		return rawDoms[i] < rawDoms[j]
	})

	nowUnix := float64(time.Now().Unix())
	type domBucket struct {
		vals  map[string]string
		order []string
	}
	buckets := make(map[string]*domBucket, len(payload.CookieData))
	for _, rawDom := range rawDoms {
		items := payload.CookieData[rawDom]
		if len(items) == 0 {
			continue
		}
		dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawDom), "."))
		if dom == "" {
			continue
		}
		b := buckets[dom]
		if b == nil {
			b = &domBucket{vals: make(map[string]string, len(items))}
			buckets[dom] = b
		}
		for _, it := range items {
			name := strings.TrimSpace(it.Name)
			if name == "" {
				continue
			}
			// Skip already-expired cookies (expirationDate == 0 means session cookie, keep it)
			if it.ExpirationDate > 0 && it.ExpirationDate < nowUnix {
				continue
			}
			if _, ok := b.vals[name]; !ok {
				b.order = append(b.order, name)
			}
			b.vals[name] = it.Value
		}
	}

	out := make(map[string]string, len(buckets))
	for dom, b := range buckets {
		parts := make([]string, 0, len(b.order))
		for _, k := range b.order {
			parts = append(parts, k+"="+b.vals[k])
		}
		if len(parts) > 0 {
			out[dom] = strings.Join(parts, "; ")
		}
	}
	lsDomains := make(map[string]bool, len(payload.LocalStorageData))
	for rawDom, kv := range payload.LocalStorageData {
		if len(kv) == 0 {
			continue
		}
		dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawDom), "."))
		if dom != "" {
			lsDomains[dom] = true
		}
	}
	ccUA := strings.TrimSpace(payload.UserAgent)
	if ccUA == "" {
		ccUA = strings.TrimSpace(payload.BrowserInfo.UserAgent)
	}
	if ccUA == "" {
		ccUA = strings.TrimSpace(payload.BrowserInfo.UserAgent2)
	}
	return &CookieCloudSnapshot{
		Cookies:             out,
		LocalStorageDomains: lsDomains,
		UserAgent:           ccUA,
	}, nil
}

// decryptCookieCloudAES decrypts CryptoJS AES-CBC OpenSSL "Salted__" payload using CookieCloud's key derivation:
// passphrase = hex(md5(uuid + "-" + password))[:16]
func decryptCookieCloudAES(encryptedB64, uuid, password string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(encryptedB64))
	if err != nil {
		return nil, err
	}
	if len(raw) < 16 || !bytes.Equal(raw[:8], []byte("Salted__")) {
		return nil, errors.New("invalid CryptoJS Salted__ header")
	}
	salt := raw[8:16]
	ciphertext := raw[16:]
	if len(ciphertext) == 0 || len(ciphertext)%aes.BlockSize != 0 {
		return nil, errors.New("invalid AES ciphertext length")
	}

	h := md5.Sum([]byte(uuid + "-" + password))
	passphrase := []byte(hex.EncodeToString(h[:])[:16])

	// OpenSSL EVP_BytesToKey (MD5, 1 iteration) -> 32-byte key + 16-byte IV
	key, iv := evpBytesToKeyMD5(passphrase, salt, 32, 16)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	plain := make([]byte, len(ciphertext))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(plain, ciphertext)
	return pkcs7Unpad(plain, aes.BlockSize)
}

func evpBytesToKeyMD5(password, salt []byte, keyLen, ivLen int) ([]byte, []byte) {
	total := keyLen + ivLen
	derived := make([]byte, 0, total)
	var prev []byte
	for len(derived) < total {
		hasher := md5.New()
		hasher.Write(prev)
		hasher.Write(password)
		hasher.Write(salt)
		prev = hasher.Sum(nil)
		derived = append(derived, prev...)
	}
	return derived[:keyLen], derived[keyLen:total]
}

func pkcs7Unpad(data []byte, blockSize int) ([]byte, error) {
	if len(data) == 0 || len(data)%blockSize != 0 {
		return nil, errors.New("invalid padded data length")
	}
	pad := int(data[len(data)-1])
	if pad <= 0 || pad > blockSize || pad > len(data) {
		return nil, errors.New("invalid PKCS7 padding")
	}
	for _, b := range data[len(data)-pad:] {
		if int(b) != pad {
			return nil, errors.New("corrupted PKCS7 padding")
		}
	}
	return data[:len(data)-pad], nil
}
