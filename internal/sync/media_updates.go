package syncengine

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

type mediaUpdate struct {
	Path       string
	UpdateType string
}

func (r *SyncResult) recordMediaUpdate(path, operation string) {
	if r.mediaUpdates == nil {
		r.mediaUpdates = make(map[string]string)
	}
	r.mediaUpdates[path] = operation
}

func (r *SyncResult) recordSTRMWrite(path string, created, updated bool) {
	if created {
		r.STRMCreated++
		r.recordMediaUpdate(path, "Created")
	} else if updated {
		r.STRMUpdated++
		r.recordMediaUpdate(path, "Modified")
	}
}

func mapMediaPath(path, rules, style string) string {
	path = strings.ReplaceAll(path, `\`, "/")
	for _, rule := range strings.FieldsFunc(rules, func(r rune) bool { return r == '\n' || r == ';' }) {
		source, target, ok := strings.Cut(rule, "#")
		source = strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(source), `\`, "/"), "/")
		target = strings.TrimRight(strings.ReplaceAll(strings.TrimSpace(target), `\`, "/"), "/")
		if ok && source != "" && (path == source || strings.HasPrefix(path, source+"/")) {
			path = target + strings.TrimPrefix(path, source)
			break
		}
	}
	if style == "windows" {
		path = strings.ReplaceAll(path, "/", `\`)
	}
	return path
}

func (e *Engine) notifyMediaServerRefresh(ctx context.Context, changes map[string]string) {
	if len(changes) == 0 {
		return
	}
	core, err := e.store.GetCoreConfig()
	if err != nil || !core.EmbyRefreshOn {
		return
	}
	config, err := e.store.GetProxyConfig()
	if err != nil || config.UpstreamURL == "" || config.APIKey == "" {
		return
	}
	updates := make([]mediaUpdate, 0, len(changes))
	for path, kind := range changes {
		updates = append(updates, mediaUpdate{Path: mapMediaPath(path, core.EmbyPathRules, core.EmbyPathStyle), UpdateType: kind})
	}
	slices.SortFunc(updates, func(a, b mediaUpdate) int { return strings.Compare(a.Path, b.Path) })
	notified, skipped, failed := 0, 0, 0
	client := &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	for batch := range slices.Chunk(updates, 200) {
		if ctx.Err() != nil {
			break
		}
		ignored, err := sendMediaUpdates(ctx, client, config.UpstreamURL, config.APIKey, batch)
		if err != nil {
			failed += len(batch)
			e.log.Warn("sync", "通知 %s 定向入库失败（%d 条）：%v", config.UpstreamType, len(batch), err)
			continue
		}
		notified += len(batch) - ignored
		skipped += ignored
	}
	if notified+skipped+failed < len(updates) {
		e.log.Warn("sync", "定向入库通知已中断，剩余 %d 条", len(updates)-notified-skipped-failed)
	}
	if skipped > 0 {
		e.log.Warn("sync", "媒体服务器未匹配 %d 条变更路径，请检查路径映射", skipped)
	}
	if notified > 0 {
		e.log.Info("sync", "已向 %s 提交 %d 条 STRM 路径变更", config.UpstreamType, notified)
	}
}

func sendMediaUpdates(ctx context.Context, client *http.Client, server, token string, updates []mediaUpdate) (int, error) {
	body, err := json.Marshal(struct{ Updates []mediaUpdate }{updates})
	if err != nil {
		return 0, err
	}
	endpoint := strings.TrimRight(server, "/") + "/Library/Media/Updated"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Emby-Token", token)
	req.Header.Set("X-Emby-Client", "SkyStrm")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return 0, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	skipped, _ := strconv.Atoi(resp.Header.Get("X-Reel-Skipped-Paths"))
	return max(0, min(skipped, len(updates))), nil
}
