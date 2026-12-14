package p115

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

func jsonScalarToString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case json.Number:
		return strings.TrimSpace(x.String())
	case float64:
		return strconv.FormatInt(int64(x), 10)
	case int64:
		return strconv.FormatInt(x, 10)
	default:
		return strings.TrimSpace(fmt.Sprint(x))
	}
}

func jsonScalarToInt64(v any) int64 {
	switch x := v.(type) {
	case nil:
		return 0
	case int64:
		return x
	case float64:
		return int64(x)
	case json.Number:
		n, _ := x.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(strings.TrimSpace(x), 10, 64)
		return n
	default:
		n, _ := strconv.ParseInt(strings.TrimSpace(fmt.Sprint(x)), 10, 64)
		return n
	}
}

// ListFilesFlat streams all files recursively under cid using 115's flat show_dir=0 pagination (1150 items/page).
func (c *Client) ListFilesFlat(ctx context.Context, cid string, onPage func(items []FileItem, total int) error) error {
	return c.ListFilesFlatByType(ctx, cid, 0, onPage)
}

// ListFilesFlatByType streams files recursively under cid filtered by 115 file type
// (0=all, 1=doc, 2=image, 3=audio, 4=video) using show_dir=0 pagination (1150 items/page).
func (c *Client) ListFilesFlatByType(ctx context.Context, cid string, fileType int, onPage func(items []FileItem, total int) error) error {
	if cid == "" {
		cid = "0"
	}
	if c.canOpenAPI() {
		err := c.listFilesFlatOpenAPI(ctx, cid, fileType, onPage)
		if err == nil || !c.canCookie() {
			return err
		}
	}
	if c.canCookie() {
		return c.listFilesFlatCookie(ctx, cid, fileType, onPage)
	}
	return errors.New("未配置有效的 115 凭据（AccessToken 或 Cookie）")
}

func (c *Client) listFilesFlatOpenAPI(ctx context.Context, cid string, fileType int, onPage func(items []FileItem, total int) error) error {
	token, err := c.ensureOpenToken(ctx)
	if err != nil {
		return err
	}
	offset := 0
	const limit = 1150
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		u := fmt.Sprintf("%s/open/ufile/files?cid=%s&limit=%d&offset=%d&show_dir=0",
			openAPIBase, url.QueryEscape(cid), limit, offset)
		if fileType > 0 {
			u += fmt.Sprintf("&type=%d", fileType)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return err
		}
		var res struct {
			State   bool   `json:"state"`
			Message string `json:"message"`
			Count   int    `json:"count"`
			Data    []struct {
				FID   any    `json:"fid"`
				PID   any    `json:"pid"`
				PC    string `json:"pc"`
				FN    string `json:"fn"`
				FC    any    `json:"fc"`
				FS    any    `json:"fs"`
				SHA1  string `json:"sha1"`
				Thumb string `json:"thumb"`
				UO    string `json:"uo"`
				Upt   any    `json:"upt"`
			} `json:"data"`
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&res); err != nil {
			return err
		}
		if !res.State {
			return fmt.Errorf("115 open api flat list failed: %s", res.Message)
		}
		page := make([]FileItem, 0, len(res.Data))
		for _, d := range res.Data {
			if jsonScalarToString(d.FC) == "0" {
				continue
			}
			fid := jsonScalarToString(d.FID)
			if fid == "" {
				continue
			}
			thumb := d.UO
			if thumb == "" {
				thumb = d.Thumb
			}
			page = append(page, FileItem{
				FileID:   fid,
				ParentID: jsonScalarToString(d.PID),
				PickCode: d.PC,
				Name:     d.FN,
				Size:     jsonScalarToInt64(d.FS),
				SHA1:     d.SHA1,
				ThumbURL: thumb,
				IsDir:    false,
				ModTime:  jsonScalarToInt64(d.Upt),
			})
		}
		if onPage != nil && len(page) > 0 {
			if err := onPage(page, res.Count); err != nil {
				return err
			}
		}
		offset += len(res.Data)
		if len(res.Data) == 0 || len(res.Data) < limit || (res.Count > 0 && offset >= res.Count) {
			break
		}
	}
	return nil
}

func (c *Client) listFilesFlatCookie(ctx context.Context, cid string, fileType int, onPage func(items []FileItem, total int) error) error {
	offset := 0
	const limit = 1150
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		u := fmt.Sprintf("%s/files?aid=1&cid=%s&o=user_ptime&asc=0&offset=%d&show_dir=0&limit=%d&snap=0&format=json",
			webAPIBase, url.QueryEscape(cid), offset, limit)
		if fileType > 0 {
			u += fmt.Sprintf("&type=%d", fileType)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return err
		}
		req.Header.Set("Cookie", c.acct.Cookie)
		body, err := c.doRequest(ctx, req)
		if err != nil {
			return err
		}
		var res struct {
			State bool   `json:"state"`
			Error string `json:"error"`
			Count int    `json:"count"`
			Data  []struct {
				FID  any    `json:"fid"`
				CID  any    `json:"cid"`
				PC   string `json:"pc"`
				N    string `json:"n"`
				S    any    `json:"s"`
				SHA1 string `json:"sha"`
				U    string `json:"u"`
				Te   any    `json:"te"`
			} `json:"data"`
		}
		dec := json.NewDecoder(bytes.NewReader(body))
		dec.UseNumber()
		if err := dec.Decode(&res); err != nil {
			return err
		}
		if !res.State {
			return fmt.Errorf("115 web api flat list failed: %s", res.Error)
		}
		page := make([]FileItem, 0, len(res.Data))
		for _, d := range res.Data {
			fid := jsonScalarToString(d.FID)
			if fid == "" {
				continue
			}
			page = append(page, FileItem{
				FileID:   fid,
				ParentID: jsonScalarToString(d.CID),
				PickCode: d.PC,
				Name:     d.N,
				Size:     jsonScalarToInt64(d.S),
				SHA1:     d.SHA1,
				ThumbURL: d.U,
				IsDir:    false,
				ModTime:  jsonScalarToInt64(d.Te),
			})
		}
		if onPage != nil && len(page) > 0 {
			if err := onPage(page, res.Count); err != nil {
				return err
			}
		}
		offset += len(res.Data)
		if len(res.Data) == 0 || len(res.Data) < limit || (res.Count > 0 && offset >= res.Count) {
			break
		}
	}
	return nil
}

// ExportDirTree triggers 115's server-side directory tree export (/files/export_dir),
// downloads the resulting tree text file, and immediately deletes the temporary file from 115.
func (c *Client) ExportDirTree(ctx context.Context, cid string) ([]byte, error) {
	if !c.canCookie() {
		return nil, errors.New("目录树导出需要 115 Cookie 通道")
	}
	if cid == "" {
		cid = "0"
	}

	form := url.Values{
		"file_ids": {cid},
		"target":   {"U_1_0"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, webAPIBase+"/files/export_dir", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Cookie", c.acct.Cookie)
	body, err := c.doRequest(ctx, req)
	if err != nil {
		return nil, err
	}

	var startRes struct {
		State bool   `json:"state"`
		Error string `json:"error"`
		Data  struct {
			ExportID any `json:"export_id"`
		} `json:"data"`
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	if err := dec.Decode(&startRes); err != nil {
		return nil, fmt.Errorf("解析目录树导出响应失败: %w", err)
	}
	exportID := jsonScalarToString(startRes.Data.ExportID)
	if !startRes.State || exportID == "" {
		return nil, fmt.Errorf("115 目录树导出启动失败: %s", startRes.Error)
	}

	pollURL := fmt.Sprintf("%s/files/export_dir?export_id=%s", webAPIBase, url.QueryEscape(exportID))
	deadline := time.Now().Add(6 * time.Minute)
	var pickCode, fileID string

	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			return nil, errors.New("115 目录树导出超时")
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(2 * time.Second):
		}

		pReq, err := http.NewRequestWithContext(ctx, http.MethodGet, pollURL, nil)
		if err != nil {
			return nil, err
		}
		pReq.Header.Set("Cookie", c.acct.Cookie)
		pBody, err := c.doRequest(ctx, pReq)
		if err != nil {
			return nil, err
		}

		var pollRes struct {
			State bool            `json:"state"`
			Error string          `json:"error"`
			Data  json.RawMessage `json:"data"`
		}
		if err := json.Unmarshal(pBody, &pollRes); err != nil {
			return nil, err
		}
		if !pollRes.State {
			return nil, fmt.Errorf("查询目录树导出进度失败: %s", pollRes.Error)
		}
		trimmed := bytes.TrimSpace(pollRes.Data)
		if len(trimmed) == 0 || trimmed[0] != '{' {
			continue // 115 returns [] while export is still running
		}
		var ready struct {
			FileID   any    `json:"file_id"`
			PickCode string `json:"pick_code"`
		}
		pdec := json.NewDecoder(bytes.NewReader(trimmed))
		pdec.UseNumber()
		if err := pdec.Decode(&ready); err == nil && strings.TrimSpace(ready.PickCode) != "" {
			pickCode = strings.TrimSpace(ready.PickCode)
			fileID = jsonScalarToString(ready.FileID)
			break
		}
	}

	if fileID != "" {
		defer func() {
			delCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_ = c.DeleteFiles(delCtx, []string{fileID})
		}()
	}

	dl, err := c.GetDownloadURL(ctx, pickCode, "")
	if err != nil {
		return nil, fmt.Errorf("获取目录树文件下载直链失败: %w", err)
	}
	data, err := c.DownloadBytes(ctx, dl.URL, dl.Headers)
	if err != nil {
		return nil, fmt.Errorf("下载目录树文件失败: %w", err)
	}
	return data, nil
}
