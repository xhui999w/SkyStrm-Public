package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

type DriverGetter interface {
	Get(accountID int64) (p115.Driver, error)
}

type Service struct {
	store   *store.Store
	drivers DriverGetter
	log     *logger.Hub
	httpCli *http.Client

	mu      sync.Mutex
	running map[string]bool
	lastMin map[string]string
	stopCh  chan struct{}
}

func NewService(st *store.Store, drivers DriverGetter, log *logger.Hub) *Service {
	_ = st.EnsureDefaultPlugins()
	return &Service{
		store:   st,
		drivers: drivers,
		log:     log,
		httpCli: &http.Client{Timeout: 30 * time.Second},
		running: make(map[string]bool),
		lastMin: make(map[string]string),
		stopCh:  make(chan struct{}),
	}
}

func (s *Service) StartScheduler(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(20 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-s.stopCh:
				return
			case now := <-ticker.C:
				s.tickCron(ctx, now)
			}
		}
	}()
}

func (s *Service) Stop() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
}

func (s *Service) tickCron(ctx context.Context, now time.Time) {
	list, err := s.store.ListPlugins()
	if err != nil {
		return
	}
	minKey := now.Format("2006-01-02 15:04")
	for _, p := range list {
		if !p.Enabled || strings.TrimSpace(p.CronExpr) == "" {
			continue
		}
		sched, err := syncengine.ParseCron(p.CronExpr)
		if err != nil || !sched.Match(now) {
			continue
		}
		s.mu.Lock()
		if s.lastMin[p.Key] == minKey {
			s.mu.Unlock()
			continue
		}
		s.lastMin[p.Key] = minKey
		s.mu.Unlock()

		key := p.Key
		go func() {
			_, _ = s.Run(ctx, key)
		}()
	}
}

func (s *Service) Run(ctx context.Context, key string) (string, error) {
	p, err := s.store.GetPlugin(key)
	if err != nil {
		return "", err
	}

	s.mu.Lock()
	if s.running[key] {
		s.mu.Unlock()
		return "", fmt.Errorf("插件 [%s] 正在运行中", p.Name)
	}
	s.running[key] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.running, key)
		s.mu.Unlock()
	}()

	s.log.Info("plugin", "开始运行插件 [%s]", p.Name)
	_ = s.store.UpdatePluginRunState(key, "running", "正在运行...")

	var summary string
	switch key {
	case "org_recognition":
		ocfg, oerr := s.store.GetOrganizeConfig()
		if oerr != nil {
			err = oerr
		} else {
			httpProxy := ""
			if coreCfg, cerr := s.store.GetCoreConfig(); cerr == nil && coreCfg != nil {
				httpProxy = strings.TrimSpace(coreCfg.HTTPProxy)
			}
			content, count, source, ferr := organizer.FetchPublicWords(ctx, httpProxy, ocfg.PublicWordsURL)
			if ferr != nil {
				err = ferr
			} else if serr := s.store.SavePublicWords(ocfg.PublicWordsURL, content); serr != nil {
				err = serr
			} else {
				summary = fmt.Sprintf("公共识别词已更新（共 %d 条，来源：%s）", count, source)
			}
		}
	case "org_rename":
		cfg, cerr := s.store.GetOrganizeConfig()
		if cerr != nil {
			err = cerr
		} else if strings.TrimSpace(cfg.MovieDirRule) == "" || strings.TrimSpace(cfg.MovieFileRule) == "" ||
			strings.TrimSpace(cfg.TVDirRule) == "" || strings.TrimSpace(cfg.SeasonDirRule) == "" || strings.TrimSpace(cfg.EpisodeFileRule) == "" {
			err = fmt.Errorf("重命名规则存在空模板，请先在「配置规则」中补全")
		} else {
			summary = "重命名模板校验通过（电影/剧集/季目录及文件模板均已就绪）"
		}
	case "org_category":
		cfg, cerr := s.store.GetOrganizeConfig()
		if cerr != nil {
			err = cerr
		} else if pol, perr := organizer.ParseCategoryPolicy(cfg.CategoryYAML); perr != nil {
			err = perr
		} else {
			summary = fmt.Sprintf("策略校验通过：电影 %d 类，剧集 %d 类", len(pol.Movie), len(pol.TV))
		}
	case "org_wash":
		cfg, cerr := s.store.GetOrganizeConfig()
		if cerr != nil {
			err = cerr
		} else if pol, perr := organizer.ParseWashPolicy(cfg.WashYAML); perr != nil {
			err = perr
		} else {
			summary = fmt.Sprintf("策略校验通过：共 %d 组洗版策略", len(pol.Strategies))
		}
	case "watcher_upload":
		wcfg, werr := s.store.GetWatcherConfig()
		if werr != nil {
			err = werr
		} else if !wcfg.Enabled || strings.TrimSpace(wcfg.WatchDir) == "" {
			summary = "未开启：请点击「配置规则」填写 Emby 媒体图片监控路径"
		} else {
			summary = fmt.Sprintf("监控运行中：%s", wcfg.WatchDir)
		}
	case "alist_sync":
		summary, err = s.runAListSync(ctx, p)
	case "library_cover":
		summary, err = s.runLibraryCover(p)
	case "p115_clean_folder":
		summary, err = s.runP115CleanFolder(ctx, p)
	case "p115_clean_recycle":
		summary, err = s.runP115CleanRecycle(ctx, p)
	case "aliyun_clean_folder":
		summary, err = s.runAliyunCleanFolder(ctx, p)
	case "aliyun_clean_recycle":
		summary, err = s.runAliyunCleanRecycle(ctx, p)
	case "pan123_clean_folder":
		summary, err = s.runPan123CleanFolder(ctx, p)
	case "pan123_clean_recycle":
		summary, err = s.runPan123CleanRecycle(ctx, p)
	case "strm_replace":
		summary, err = s.runSTRMReplace(p)
	default:
		err = fmt.Errorf("未知插件: %s", key)
	}

	if err != nil {
		_ = s.store.UpdatePluginRunState(key, "failed", err.Error())
		s.log.Warn("plugin", "插件 [%s] 执行失败: %v", p.Name, err)
		return "", err
	}
	_ = s.store.UpdatePluginRunState(key, "success", summary)
	s.log.Info("plugin", "插件 [%s] 完成: %s", p.Name, summary)
	return summary, nil
}

// 1. ALIST同步
func (s *Service) runAListSync(ctx context.Context, p *model.PluginConfig) (string, error) {
	baseURL := strings.TrimRight(strSetting(p.Settings, "alist_url"), "/")
	if baseURL == "" {
		return "", errors.New("请先配置 AList / OpenList 地址")
	}
	token := strSetting(p.Settings, "token")
	remoteRoot := strSetting(p.Settings, "remote_path")
	if remoteRoot == "" {
		remoteRoot = "/"
	}
	localDir := strSetting(p.Settings, "local_dir")
	if localDir == "" {
		localDir = "./strm/alist"
	}
	extSet := make(map[string]bool)
	for _, x := range strings.Split(strSetting(p.Settings, "video_exts"), ",") {
		x = strings.TrimPrefix(strings.ToLower(strings.TrimSpace(x)), ".")
		if x != "" {
			extSet[x] = true
		}
	}
	if len(extSet) == 0 {
		extSet = map[string]bool{"mp4": true, "mkv": true, "iso": true, "ts": true, "avi": true}
	}

	queue := []string{remoteRoot}
	dirs, created := 0, 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		dirs++

		payload, _ := json.Marshal(map[string]any{"path": cur, "page": 1, "per_page": 0, "refresh": false})
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+"/api/fs/list", bytes.NewReader(payload))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("Authorization", token)
		}
		resp, err := s.httpCli.Do(req)
		if err != nil {
			return "", fmt.Errorf("连接 AList 失败: %w", err)
		}
		var res struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
			Data    struct {
				Content []struct {
					Name  string `json:"name"`
					IsDir bool   `json:"is_dir"`
				} `json:"content"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		_ = resp.Body.Close()
		if res.Code != 200 {
			return "", fmt.Errorf("AList 返回错误 (%d): %s", res.Code, res.Message)
		}
		for _, item := range res.Data.Content {
			childPath := path.Join(cur, item.Name)
			if item.IsDir {
				queue = append(queue, childPath)
				continue
			}
			ext := strings.TrimPrefix(strings.ToLower(filepath.Ext(item.Name)), ".")
			if !extSet[ext] {
				continue
			}
			rel := strings.TrimPrefix(childPath, strings.TrimRight(remoteRoot, "/"))
			rel = strings.TrimLeft(rel, "/")
			strmRel := strings.TrimSuffix(rel, filepath.Ext(rel)) + ".strm"
			fullLocal := filepath.Join(localDir, filepath.FromSlash(strmRel))
			if err := os.MkdirAll(filepath.Dir(fullLocal), 0o755); err != nil {
				continue
			}
			directURL := baseURL + "/d/" + strings.TrimLeft(childPath, "/")
			if os.WriteFile(fullLocal, []byte(directURL+"\n"), 0o644) == nil {
				created++
			}
		}
	}
	return fmt.Sprintf("AList 同步完成：扫描目录 %d 个，生成 STRM %d 个", dirs, created), nil
}

// 2. 媒体库封面生成
func (s *Service) runLibraryCover(p *model.PluginConfig) (string, error) {
	mediaDir := strSetting(p.Settings, "media_dir")
	if mediaDir == "" {
		mediaDir = "./strm"
	}
	outDir := strSetting(p.Settings, "output_dir")
	if outDir == "" {
		outDir = "./data/covers"
	}
	libName := strSetting(p.Settings, "library_name")
	if libName == "" {
		libName = "影视库"
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", err
	}

	var posters []string
	_ = filepath.WalkDir(mediaDir, func(fp string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || len(posters) >= 6 {
			return nil
		}
		ext := strings.ToLower(filepath.Ext(d.Name()))
		if ext == ".jpg" || ext == ".jpeg" || ext == ".png" {
			posters = append(posters, fp)
		}
		return nil
	})

	// Compose a crisp 960x540 (16:9) cover PNG with gradient backdrop and up to 3 poster tiles
	const W, H = 960, 540
	canvas := image.NewRGBA(image.Rect(0, 0, W, H))
	for y := 0; y < H; y++ {
		for x := 0; x < W; x++ {
			r := uint8(18 + (x*25)/W)
			g := uint8(35 + (y*40)/H)
			b := uint8(75 + ((x+y)*75)/(W+H))
			canvas.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: 255})
		}
	}

	placed := 0
	for i, pf := range posters {
		if i >= 3 {
			break
		}
		f, err := os.Open(pf)
		if err != nil {
			continue
		}
		img, _, err := image.Decode(f)
		_ = f.Close()
		if err != nil {
			continue
		}
		dstX := 420 + i*165
		dstRect := image.Rect(dstX, 90, dstX+150, 320)
		draw.Draw(canvas, dstRect, img, img.Bounds().Min, draw.Over)
		placed++
	}

	outFile := filepath.Join(outDir, libName+".png")
	f, err := os.Create(outFile)
	if err != nil {
		return "", err
	}
	defer f.Close()
	if err := png.Encode(f, canvas); err != nil {
		return "", err
	}
	return fmt.Sprintf("封面生成完成: %s (合成海报 %d 张)", outFile, placed), nil
}

// 3. 115文件夹清空
func (s *Service) runP115CleanFolder(ctx context.Context, p *model.PluginConfig) (string, error) {
	cidsRaw := strSetting(p.Settings, "cids")
	if cidsRaw == "" {
		return "", errors.New("请先配置目标 115 文件夹 CID")
	}
	acctID := int64(intSetting(p.Settings, "account_id", 1))
	keepDays := intSetting(p.Settings, "keep_days", 0)
	cutoff := int64(0)
	if keepDays > 0 {
		cutoff = time.Now().AddDate(0, 0, -keepDays).Unix()
	}

	drv, err := s.drivers.Get(acctID)
	if err != nil {
		return "", err
	}
	deleted := 0
	for _, cid := range strings.Split(cidsRaw, ",") {
		cid = strings.TrimSpace(cid)
		if cid == "" {
			continue
		}
		if cid == "0" {
			return "", errors.New("安全拦截：禁止清空 115 根目录 (cid=0)")
		}
		items, err := drv.ListFiles(ctx, cid)
		if err != nil {
			return "", err
		}
		var ids []string
		for _, it := range items {
			if cutoff > 0 && it.ModTime > cutoff {
				continue
			}
			ids = append(ids, it.FileID)
		}
		if len(ids) > 0 {
			if err := drv.DeleteFiles(ctx, ids); err != nil {
				return "", err
			}
			deleted += len(ids)
		}
	}
	return fmt.Sprintf("115 文件夹清空完成：共删除 %d 项", deleted), nil
}

// 4. 115回收站清空
func (s *Service) runP115CleanRecycle(ctx context.Context, p *model.PluginConfig) (string, error) {
	acctID := int64(intSetting(p.Settings, "account_id", 1))
	pwd := strSetting(p.Settings, "password")
	drv, err := s.drivers.Get(acctID)
	if err != nil {
		return "", err
	}
	if err := drv.CleanRecycleBin(ctx, pwd); err != nil {
		return "", err
	}
	return "115 回收站已清空", nil
}

// 5 & 6. 阿里云盘文件夹清空 / 回收站清空
func (s *Service) aliyunAccessToken(ctx context.Context, refreshToken string) (string, string, error) {
	if strings.TrimSpace(refreshToken) == "" {
		return "", "", errors.New("请先配置阿里云盘 Refresh Token")
	}
	payload, _ := json.Marshal(map[string]string{"grant_type": "refresh_token", "refresh_token": strings.TrimSpace(refreshToken)})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://auth.aliyundrive.com/v2/account/token", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpCli.Do(req)
	if err != nil {
		return "", "", err
	}
	defer resp.Body.Close()
	var res struct {
		AccessToken    string `json:"access_token"`
		DefaultDriveID string `json:"default_drive_id"`
		Message        string `json:"message"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	if res.AccessToken == "" {
		return "", "", fmt.Errorf("阿里云盘刷新 Token 失败: %s", res.Message)
	}
	return res.AccessToken, res.DefaultDriveID, nil
}

func (s *Service) runAliyunCleanFolder(ctx context.Context, p *model.PluginConfig) (string, error) {
	folderIDs := strSetting(p.Settings, "folder_ids")
	if folderIDs == "" {
		return "", errors.New("请先配置目标阿里云盘文件夹 ID")
	}
	tok, defaultDrive, err := s.aliyunAccessToken(ctx, strSetting(p.Settings, "refresh_token"))
	if err != nil {
		return "", err
	}
	driveID := strSetting(p.Settings, "drive_id")
	if driveID == "" {
		driveID = defaultDrive
	}
	deleted := 0
	for _, fid := range strings.Split(folderIDs, ",") {
		fid = strings.TrimSpace(fid)
		if fid == "" || fid == "root" {
			return "", errors.New("安全拦截：禁止清空阿里云盘根目录 (root)")
		}
		listBody, _ := json.Marshal(map[string]any{"drive_id": driveID, "parent_file_id": fid, "limit": 100})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.aliyundrive.com/adrive/v3/file/list", bytes.NewReader(listBody))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := s.httpCli.Do(req)
		if err != nil {
			return "", err
		}
		var lr struct {
			Items []struct {
				FileID string `json:"file_id"`
			} `json:"items"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&lr)
		_ = resp.Body.Close()
		for _, it := range lr.Items {
			tb, _ := json.Marshal(map[string]string{"drive_id": driveID, "file_id": it.FileID})
			treq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.aliyundrive.com/v2/recyclebin/trash", bytes.NewReader(tb))
			treq.Header.Set("Authorization", "Bearer "+tok)
			treq.Header.Set("Content-Type", "application/json")
			if tr, err := s.httpCli.Do(treq); err == nil {
				_ = tr.Body.Close()
				deleted++
			}
		}
	}
	return fmt.Sprintf("阿里云盘文件夹清空完成：移入回收站 %d 项", deleted), nil
}

func (s *Service) runAliyunCleanRecycle(ctx context.Context, p *model.PluginConfig) (string, error) {
	tok, defaultDrive, err := s.aliyunAccessToken(ctx, strSetting(p.Settings, "refresh_token"))
	if err != nil {
		return "", err
	}
	driveID := strSetting(p.Settings, "drive_id")
	if driveID == "" {
		driveID = defaultDrive
	}
	body, _ := json.Marshal(map[string]string{"drive_id": driveID})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://api.aliyundrive.com/v2/recyclebin/clear", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.httpCli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return "", fmt.Errorf("清空阿里云盘回收站失败: HTTP %d", resp.StatusCode)
	}
	return "阿里云盘回收站已清空", nil
}

// 7 & 8. 123云盘文件夹清空 / 回收站清空
func (s *Service) runPan123CleanFolder(ctx context.Context, p *model.PluginConfig) (string, error) {
	tok := strSetting(p.Settings, "access_token")
	fids := strSetting(p.Settings, "folder_ids")
	if tok == "" || fids == "" {
		return "", errors.New("请先配置 123 云盘 AccessToken 和目标文件夹 ID")
	}
	deleted := 0
	for _, fid := range strings.Split(fids, ",") {
		fid = strings.TrimSpace(fid)
		if fid == "" || fid == "0" {
			return "", errors.New("安全拦截：禁止清空 123 云盘根目录 (0)")
		}
		u := "https://open-api.123pan.com/api/v2/file/list?parentFileId=" + url.QueryEscape(fid) + "&limit=100"
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Platform", "open_platform")
		resp, err := s.httpCli.Do(req)
		if err != nil {
			return "", err
		}
		var lr struct {
			Code int `json:"code"`
			Data struct {
				FileList []struct {
					FileID int64 `json:"fileId"`
				} `json:"fileList"`
			} `json:"data"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&lr)
		_ = resp.Body.Close()
		var ids []int64
		for _, f := range lr.Data.FileList {
			ids = append(ids, f.FileID)
		}
		if len(ids) > 0 {
			tb, _ := json.Marshal(map[string]any{"fileIDs": ids})
			treq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://open-api.123pan.com/api/v1/file/trash", bytes.NewReader(tb))
			treq.Header.Set("Authorization", "Bearer "+tok)
			treq.Header.Set("Platform", "open_platform")
			treq.Header.Set("Content-Type", "application/json")
			if tr, err := s.httpCli.Do(treq); err == nil {
				_ = tr.Body.Close()
				deleted += len(ids)
			}
		}
	}
	return fmt.Sprintf("123 云盘文件夹清空完成：共移入回收站 %d 项", deleted), nil
}

func (s *Service) runPan123CleanRecycle(ctx context.Context, p *model.PluginConfig) (string, error) {
	tok := strSetting(p.Settings, "access_token")
	if tok == "" {
		return "", errors.New("请先配置 123 云盘 AccessToken")
	}
	u := "https://open-api.123pan.com/api/v2/file/list?trashed=true&limit=100"
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Platform", "open_platform")
	resp, err := s.httpCli.Do(req)
	if err != nil {
		return "", err
	}
	var lr struct {
		Data struct {
			FileList []struct {
				FileID int64 `json:"fileId"`
			} `json:"fileList"`
		} `json:"data"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&lr)
	_ = resp.Body.Close()
	if len(lr.Data.FileList) == 0 {
		return "123 云盘回收站已为空", nil
	}
	var ids []int64
	for _, f := range lr.Data.FileList {
		ids = append(ids, f.FileID)
	}
	body, _ := json.Marshal(map[string]any{"fileIDs": ids})
	dreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, "https://open-api.123pan.com/api/v1/file/delete", bytes.NewReader(body))
	dreq.Header.Set("Authorization", "Bearer "+tok)
	dreq.Header.Set("Platform", "open_platform")
	dreq.Header.Set("Content-Type", "application/json")
	dresp, err := s.httpCli.Do(dreq)
	if err != nil {
		return "", err
	}
	_ = dresp.Body.Close()
	return fmt.Sprintf("123 云盘回收站清空完成：彻底删除 %d 项", len(ids)), nil
}

// 9. STRM字符串替换
func (s *Service) runSTRMReplace(p *model.PluginConfig) (string, error) {
	dir := strSetting(p.Settings, "strm_dir")
	oldStr := strSetting(p.Settings, "old_str")
	newStr := strSetting(p.Settings, "new_str")
	if dir == "" || oldStr == "" {
		return "", errors.New("请先配置本地 STRM 目录与需要替换的原字符串")
	}
	scanned, replaced := 0, 0
	err := filepath.WalkDir(dir, func(fp string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		if !strings.EqualFold(filepath.Ext(d.Name()), ".strm") {
			return nil
		}
		scanned++
		raw, rerr := os.ReadFile(fp)
		if rerr != nil {
			return nil
		}
		content := string(raw)
		if strings.Contains(content, oldStr) {
			updated := strings.ReplaceAll(content, oldStr, newStr)
			if os.WriteFile(fp, []byte(updated), 0o644) == nil {
				replaced++
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("STRM 替换完成：扫描 %d 个文件，成功替换 %d 个", scanned, replaced), nil
}

func strSetting(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if v, ok := m[key]; ok && v != nil {
		return strings.TrimSpace(fmt.Sprintf("%v", v))
	}
	return ""
}

func intSetting(m map[string]any, key string, def int) int {
	if m == nil {
		return def
	}
	v, ok := m[key]
	if !ok || v == nil {
		return def
	}
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	}
	return def
}
