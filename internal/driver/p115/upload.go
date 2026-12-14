package p115

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/deadblue/elevengo"
)

const (
	singlePutMaxBytes = 4 * 1024 * 1024 * 1024 // 4 GiB threshold for single PUT vs OSS multipart
	ossPartSizeBytes  = 64 * 1024 * 1024       // 64 MiB per multipart chunk
)

// UploadProgressFunc reports upload progress in bytes.
type UploadProgressFunc func(uploaded, total int64)

// ErrRapidUploadMiss is returned when rapidOnly=true and 115 does not have a matching SHA1 on its servers.
var ErrRapidUploadMiss = errors.New("115 上没有相同内容，需要真实上传")

// LocalFileUploader is an optional interface implemented by *p115.Client for uploading
// large local video files to 115 via Cookie rapid-upload + Aliyun OSS multipart fallback.
type LocalFileUploader interface {
	UploadLocalFile(ctx context.Context, parentCID, localPath string, onProgress UploadProgressFunc) (rapid bool, err error)
}

// RapidOnlyLocalUploader extends LocalFileUploader with a rapidOnly mode that never falls back to OSS upload.
type RapidOnlyLocalUploader interface {
	LocalFileUploader
	UploadLocalFileOpts(ctx context.Context, parentCID, localPath string, rapidOnly bool, onProgress UploadProgressFunc) (rapid bool, err error)
}

type progressReader struct {
	r          io.Reader
	total      int64
	uploaded   int64
	lastReport time.Time
	cb         UploadProgressFunc
}

func (p *progressReader) Read(buf []byte) (int, error) {
	n, err := p.r.Read(buf)
	if n > 0 {
		p.uploaded += int64(n)
		if p.cb != nil && (time.Since(p.lastReport) >= 500*time.Millisecond || p.uploaded >= p.total) {
			p.lastReport = time.Now()
			p.cb(p.uploaded, p.total)
		}
	}
	return n, err
}

// UploadLocalFile uploads a local file on disk to 115 parentCID using Cookie credentials:
//   - Always tries 115 rapid upload (SHA1 + pre-hash) first via elevengo.
//   - Falls back to pre-signed single PUT (<= 4 GiB) or Aliyun OSS Multipart Upload (> 4 GiB).
func (c *Client) UploadLocalFile(ctx context.Context, parentCID, localPath string, onProgress UploadProgressFunc) (bool, error) {
	return c.UploadLocalFileOpts(ctx, parentCID, localPath, false, onProgress)
}

func (c *Client) UploadLocalFileOpts(ctx context.Context, parentCID, localPath string, rapidOnly bool, onProgress UploadProgressFunc) (bool, error) {
	if !c.canCookie() {
		return false, errors.New("上传本地文件到 115 需要配置有效的 115 Cookie")
	}
	stat, err := os.Stat(localPath)
	if err != nil {
		return false, fmt.Errorf("读取本地文件失败: %w", err)
	}
	if stat.IsDir() {
		return false, errors.New("不能直接将目录作为单文件上传")
	}
	fileSize := stat.Size()
	if fileSize <= 0 {
		return false, errors.New("本地文件为空 (0 字节)")
	}
	fileName := filepath.Base(localPath)
	if parentCID == "" {
		parentCID = "0"
	}

	f, err := os.Open(localPath)
	if err != nil {
		return false, fmt.Errorf("打开本地文件失败: %w", err)
	}
	defer f.Close()

	// Use a dedicated HTTP client without short timeout for large OSS transfers.
	// IMPORTANT: Pass empty UA so elevengo retains its own 115Browser/<appVer> UA,
	// which uplb.115.com/4.0/initupload.php strictly validates against appversion & token.
	uploadHTTP := &http.Client{Timeout: 0}
	agent, err := c.newElevengoAgent(ctx, "")
	if err != nil {
		return false, fmt.Errorf("初始化 115 上传代理失败: %w", err)
	}

	if fileSize <= singlePutMaxBytes {
		var ticket elevengo.UploadTicket
		if err := agent.UploadCreateTicket(parentCID, fileName, f, &ticket); err != nil {
			return false, fmt.Errorf("申请 115 上传凭证失败: %w", err)
		}
		if ticket.Exist {
			if onProgress != nil {
				onProgress(fileSize, fileSize)
			}
			return true, nil
		}
		if rapidOnly {
			return false, ErrRapidUploadMiss
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return false, err
		}
		pr := &progressReader{r: f, total: fileSize, cb: onProgress}
		verb := ticket.Verb
		if verb == "" {
			verb = http.MethodPut
		}
		req, err := http.NewRequestWithContext(ctx, verb, ticket.Url, pr)
		if err != nil {
			return false, err
		}
		req.ContentLength = fileSize
		for k, v := range ticket.Header {
			req.Header.Set(k, v)
		}
		resp, err := uploadHTTP.Do(req)
		if err != nil {
			return false, fmt.Errorf("上传文件到 115 OSS 失败: %w", err)
		}
		defer resp.Body.Close()
		respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			return false, fmt.Errorf("115 OSS 上传返回 HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
		}
		if onProgress != nil {
			onProgress(fileSize, fileSize)
		}
		return false, nil
	}

	// Large file (> 4 GiB): use OSS Multipart Upload via UploadCreateOssTicket
	var ossTicket elevengo.UploadOssTicket
	if err := agent.UploadCreateOssTicket(parentCID, fileName, f, &ossTicket); err != nil {
		return false, fmt.Errorf("申请 115 大文件 OSS 上传凭证失败: %w", err)
	}
	if ossTicket.Exist {
		if onProgress != nil {
			onProgress(fileSize, fileSize)
		}
		return true, nil
	}
	if rapidOnly {
		return false, ErrRapidUploadMiss
	}
	if err := uploadViaAliyunOSSMultipart(ctx, uploadHTTP, f, fileSize, &ossTicket, onProgress); err != nil {
		return false, err
	}
	return false, nil
}

type ossInitResult struct {
	UploadID string `xml:"UploadId"`
}

type ossCompletePart struct {
	PartNumber int    `xml:"PartNumber"`
	ETag       string `xml:"ETag"`
}

type ossCompleteReq struct {
	XMLName xml.Name          `xml:"CompleteMultipartUpload"`
	Parts   []ossCompletePart `xml:"Part"`
}

func ossHostAndURL(endpoint, bucket, object, rawQuery string) (string, string) {
	ep := strings.TrimSpace(endpoint)
	scheme := "https"
	if strings.HasPrefix(ep, "http://") {
		scheme = "http"
		ep = strings.TrimPrefix(ep, "http://")
	} else {
		ep = strings.TrimPrefix(ep, "https://")
	}
	ep = strings.TrimRight(ep, "/")
	host := bucket + "." + ep
	escapedObj := escapeOSSObject(object)
	u := fmt.Sprintf("%s://%s/%s", scheme, host, escapedObj)
	if rawQuery != "" {
		u += "?" + rawQuery
	}
	return host, u
}

func escapeOSSObject(object string) string {
	parts := strings.Split(strings.TrimLeft(object, "/"), "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return strings.Join(parts, "/")
}

func signOSSRequest(req *http.Request, accessKeyID, accessKeySecret, bucket, object, subResource string) {
	dateStr := time.Now().UTC().Format(http.TimeFormat)
	req.Header.Set("Date", dateStr)
	contentMD5 := req.Header.Get("Content-MD5")
	contentType := req.Header.Get("Content-Type")

	// CanonicalizedOSSHeaders
	ossHdrKeys := make([]string, 0)
	ossHdrMap := make(map[string]string)
	for k, vals := range req.Header {
		lk := strings.ToLower(strings.TrimSpace(k))
		if strings.HasPrefix(lk, "x-oss-") {
			ossHdrKeys = append(ossHdrKeys, lk)
			ossHdrMap[lk] = strings.Join(vals, ",")
		}
	}
	sort.Strings(ossHdrKeys)
	var canonHdrs strings.Builder
	for _, k := range ossHdrKeys {
		canonHdrs.WriteString(k)
		canonHdrs.WriteByte(':')
		canonHdrs.WriteString(strings.TrimSpace(ossHdrMap[k]))
		canonHdrs.WriteByte('\n')
	}

	canonRes := "/" + bucket + "/" + strings.TrimLeft(object, "/")
	if subResource != "" {
		canonRes += "?" + subResource
	}
	stringToSign := req.Method + "\n" + contentMD5 + "\n" + contentType + "\n" + dateStr + "\n" + canonHdrs.String() + canonRes
	mac := hmac.New(sha1.New, []byte(accessKeySecret))
	mac.Write([]byte(stringToSign))
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	req.Header.Set("Authorization", "OSS "+accessKeyID+":"+sig)
}

func uploadViaAliyunOSSMultipart(
	ctx context.Context,
	cli *http.Client,
	f *os.File,
	fileSize int64,
	t *elevengo.UploadOssTicket,
	onProgress UploadProgressFunc,
) error {
	// 1. InitiateMultipartUpload
	_, initURL := ossHostAndURL(t.Client.Endpoint, t.Bucket, t.Object, "uploads")
	initReq, err := http.NewRequestWithContext(ctx, http.MethodPost, initURL, nil)
	if err != nil {
		return err
	}
	if t.Client.SecurityToken != "" {
		initReq.Header.Set("x-oss-security-token", t.Client.SecurityToken)
	}
	signOSSRequest(initReq, t.Client.AccessKeyId, t.Client.AccessKeySecret, t.Bucket, t.Object, "uploads")
	initResp, err := cli.Do(initReq)
	if err != nil {
		return fmt.Errorf("初始化 OSS 分片上传失败: %w", err)
	}
	initBody, _ := io.ReadAll(io.LimitReader(initResp.Body, 1<<20))
	_ = initResp.Body.Close()
	if initResp.StatusCode < 200 || initResp.StatusCode >= 300 {
		return fmt.Errorf("初始化 OSS 分片上传返回 HTTP %d: %s", initResp.StatusCode, strings.TrimSpace(string(initBody)))
	}
	var initRes ossInitResult
	if err := xml.Unmarshal(initBody, &initRes); err != nil || initRes.UploadID == "" {
		return fmt.Errorf("解析 OSS UploadId 失败: %s", strings.TrimSpace(string(initBody)))
	}

	// 2. Upload parts sequentially (memory-safe SectionReader)
	partSize := int64(ossPartSizeBytes)
	if fileSize/partSize >= 9000 {
		partSize = (fileSize / 8000) + 1
	}
	var parts []ossCompletePart
	var uploadedTotal int64
	partNum := 1
	for offset := int64(0); offset < fileSize; offset += partSize {
		chunkLen := partSize
		if offset+chunkLen > fileSize {
			chunkLen = fileSize - offset
		}
		subRes := fmt.Sprintf("partNumber=%d&uploadId=%s", partNum, initRes.UploadID)
		_, partURL := ossHostAndURL(t.Client.Endpoint, t.Bucket, t.Object, subRes)
		sr := io.NewSectionReader(f, offset, chunkLen)
		baseUploaded := uploadedTotal
		pr := &progressReader{
			r:     sr,
			total: chunkLen,
			cb: func(u, _ int64) {
				if onProgress != nil {
					onProgress(baseUploaded+u, fileSize)
				}
			},
		}
		pReq, err := http.NewRequestWithContext(ctx, http.MethodPut, partURL, pr)
		if err != nil {
			return err
		}
		pReq.ContentLength = chunkLen
		if t.Client.SecurityToken != "" {
			pReq.Header.Set("x-oss-security-token", t.Client.SecurityToken)
		}
		signOSSRequest(pReq, t.Client.AccessKeyId, t.Client.AccessKeySecret, t.Bucket, t.Object, subRes)
		pResp, err := cli.Do(pReq)
		if err != nil {
			return fmt.Errorf("上传分片 #%d 失败: %w", partNum, err)
		}
		pBody, _ := io.ReadAll(io.LimitReader(pResp.Body, 1<<20))
		etag := pResp.Header.Get("ETag")
		_ = pResp.Body.Close()
		if pResp.StatusCode < 200 || pResp.StatusCode >= 300 || etag == "" {
			return fmt.Errorf("上传分片 #%d 返回 HTTP %d: %s", partNum, pResp.StatusCode, strings.TrimSpace(string(pBody)))
		}
		parts = append(parts, ossCompletePart{PartNumber: partNum, ETag: etag})
		uploadedTotal += chunkLen
		if onProgress != nil {
			onProgress(uploadedTotal, fileSize)
		}
		partNum++
	}

	// 3. CompleteMultipartUpload with 115 callback headers
	xmlBytes, err := xml.Marshal(ossCompleteReq{Parts: parts})
	if err != nil {
		return err
	}
	subRes := "uploadId=" + initRes.UploadID
	_, compURL := ossHostAndURL(t.Client.Endpoint, t.Bucket, t.Object, subRes)
	cReq, err := http.NewRequestWithContext(ctx, http.MethodPost, compURL, bytes.NewReader(xmlBytes))
	if err != nil {
		return err
	}
	cReq.ContentLength = int64(len(xmlBytes))
	cReq.Header.Set("Content-Type", "application/xml")
	if t.Client.SecurityToken != "" {
		cReq.Header.Set("x-oss-security-token", t.Client.SecurityToken)
	}
	if t.Callback != "" {
		cReq.Header.Set("x-oss-callback", t.Callback)
	}
	if t.CallbackVar != "" {
		cReq.Header.Set("x-oss-callback-var", t.CallbackVar)
	}
	signOSSRequest(cReq, t.Client.AccessKeyId, t.Client.AccessKeySecret, t.Bucket, t.Object, subRes)
	cResp, err := cli.Do(cReq)
	if err != nil {
		return fmt.Errorf("完成 OSS 分片合并失败: %w", err)
	}
	cBody, _ := io.ReadAll(io.LimitReader(cResp.Body, 1<<20))
	_ = cResp.Body.Close()
	if cResp.StatusCode < 200 || cResp.StatusCode >= 300 {
		return fmt.Errorf("完成 OSS 分片合并返回 HTTP %d: %s", cResp.StatusCode, strings.TrimSpace(string(cBody)))
	}
	if onProgress != nil {
		onProgress(fileSize, fileSize)
	}
	return nil
}

// ParseOSSPartCount is a small helper for tests verifying part math.
func ParseOSSPartCount(fileSize int64) int {
	if fileSize <= 0 {
		return 0
	}
	partSize := int64(ossPartSizeBytes)
	if fileSize/partSize >= 9000 {
		partSize = (fileSize / 8000) + 1
	}
	return int((fileSize + partSize - 1) / partSize)
}

var _ = strconv.Itoa // keep strconv available if needed
