package api

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/organizer"
	"skystrm/internal/pt"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

var errSYTransferClaimed = errors.New("该文件已有转存记录，请先检查 115 目标目录")

func (s *Server) trySYAutoTransfer(ctx context.Context, sub store.SYManagedSubscription, results []syResource, missingEpisodes map[int]bool) error {
	if !sub.Details.AutoSave || sub.Details.Provider != "115" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()

	syCfg, _ := s.store.GetSYSettings(ctx)
	eff := resolveSYEffectiveStrategy(syCfg, sub.Details, sub.Kind)

	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		return err
	}
	if sub.Details.Season == 0 && eff.SkipInLibrary {
		ready, err := s.syInLibrary(ctx, full.LocalDir, sub.Kind, sub.Details.TMDBID, sub.Title, sub.Episode)
		if err != nil || ready {
			return err
		}
	}
	accountID, target, driver, err := s.syAutoTransferTarget(sub)
	if err != nil {
		return err
	}
	if sub.Details.Season > 0 {
		if full.LocalDir == "" || full.RemoteCID == "" {
			return errors.New("请先设置 STRM 媒体库和输出目录")
		}
		if err := s.syPendingSeasonTransfer(ctx, sub, accountID, target, missingEpisodes); err != nil {
			return err
		}
	}
	savedAnyShare := false
	for _, resource := range results {
		// PT resource ranked at this position: push to qBittorrent when enabled
		if resource.Provider == "pt" && eff.AutoPushQB && s.ptSvc != nil {
			if sub.Details.SourceURL == "" && !syResourceLooksLikeTitle(resource.Note, sub.Title) {
				continue
			}
			if perr := s.submitSYPTAutoPush(ctx, sub, accountID, target, resource); perr != nil {
				if errors.Is(perr, errSYTransferClaimed) {
					return nil
				}
				if s.log != nil {
					s.log.Warn("skymedia", "订阅 #%d 推送 PT 种子到 qBittorrent 失败: %v", sub.ID, perr)
				}
				continue
			}
			return nil
		}
		if !syValid115ShareURL(resource.URL) || (sub.Details.SourceURL == "" && !syResourceLooksLikeTitle(resource.Note, sub.Title)) {
			continue
		}
		code, password := syResourceShareCodes(resource.URL, resource.Password)
		if sub.Details.Season > 0 {
			if len(missingEpisodes) == 0 {
				break
			}
			plan, err := syPlanSeasonPack(ctx, driver, code, password, sub.Details.Season, missingEpisodes)
			if err != nil {
				s.log.Warn("skymedia", "订阅 #%d 的一条整季分享无法读取", sub.ID)
				continue
			}
			if saved := s.syApplySeasonPlan(ctx, driver, sub, accountID, target, code, password, plan, missingEpisodes); saved > 0 {
				savedAnyShare = true
				s.log.Info("skymedia", "订阅 #%d 已转存 %d 集到 115，等待整理和同步", sub.ID, saved)
				s.scheduleSYPostTransfer(target, "订阅自动转存完成")
			}
			if err := s.syPendingSeasonTransfer(ctx, sub, accountID, target, missingEpisodes); err != nil {
				return err
			}
			continue
		}
		picked, ok := syPickAutoTransferVideo(ctx, driver, code, password, sub)
		if !ok {
			continue
		}
		_, err = s.trackSYIngest(ctx, driver, sub, accountID, target, code, password, picked, 0)
		if errors.Is(err, errSYTransferClaimed) {
			return nil
		}
		if err == nil {
			s.log.Info("skymedia", "订阅 #%d 已转存正片「%s」到 115，等待自动整理和同步", sub.ID, picked.Name)
			s.scheduleSYPostTransfer(target, "订阅自动转存完成")
		}
		return err
	}

	// Pass 2: fallback to magnet:? / ed2k:// offline download when no direct 115 share link transferred
	if !savedAnyShare && (sub.Details.Season == 0 || len(missingEpisodes) > 0 || syIsOfflineURL(sub.Details.SourceURL)) {
		offlineTarget := target
		if sub.Details.TargetCID == "" {
			if syCfg, serr := s.store.GetSYSettings(ctx); serr == nil && strings.TrimSpace(syCfg.OfflineTargetCID) != "" {
				offlineTarget = strings.TrimSpace(syCfg.OfflineTargetCID)
			}
		}
		for _, resource := range results {
			if !syIsOfflineURL(resource.URL) || (sub.Details.SourceURL == "" && !syResourceLooksLikeTitle(resource.Note, sub.Title)) {
				continue
			}
			if err := s.submitSYOfflineAutoTransfer(ctx, driver, sub, accountID, offlineTarget, resource); err != nil {
				if errors.Is(err, errSYTransferClaimed) {
					return nil
				}
				if s.log != nil {
					s.log.Warn("skymedia", "订阅 #%d 提交 115 离线下载失败: %v", sub.ID, err)
				}
				continue
			}
			return nil
		}
	}
	return nil
}

func (s *Server) submitSYOfflineAutoTransfer(ctx context.Context, driver p115.Driver, sub store.SYManagedSubscription, accountID int64, target string, resource syResource) error {
	dedupID := syOfflineDedupKey(resource.URL)
	name := strings.TrimSpace(strings.Split(resource.Note, "\n")[0])
	if name == "" {
		name = sub.Title + "（离线任务）"
	}
	job, err := s.store.EnsureSYIngestTransfer(ctx, store.SYIngestTransfer{
		SubscriptionID: sub.ID,
		AccountID:      accountID,
		TargetCID:      target,
		ShareCode:      "offline",
		ReceiveCode:    "",
		FileID:         dedupID,
		Name:           name,
		Season:         sub.Details.Season,
	})
	if err != nil {
		return err
	}
	claimed, err := s.store.BeginSYIngestTransfer(ctx, job, false)
	if err != nil {
		return err
	}
	if !claimed {
		return errSYTransferClaimed
	}
	addErr := driver.AddOfflineTask(ctx, []string{resource.URL}, target)
	state := "saved"
	if addErr != nil {
		state = "rejected"
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.store.FinishSYIngestTransfer(persist, job, "pending", state, "")
	if addErr != nil {
		return addErr
	}
	if s.log != nil {
		s.log.Info("skymedia", "订阅 #%d 已提交 115 离线下载「%s」到目录 CID=%s", sub.ID, name, target)
	}
	return nil
}

func (s *Server) submitSYPTAutoPush(ctx context.Context, sub store.SYManagedSubscription, accountID int64, target string, resource syResource) error {
	dedupID := syPTDedupKey(resource.PTSiteID, resource.URL)
	name := strings.TrimSpace(strings.Split(resource.Note, "\n")[0])
	if name == "" {
		name = sub.Title + "（PT 种子）"
	}
	job, err := s.store.EnsureSYIngestTransfer(ctx, store.SYIngestTransfer{
		SubscriptionID: sub.ID,
		AccountID:      accountID,
		TargetCID:      target,
		ShareCode:      "pt",
		ReceiveCode:    "",
		FileID:         dedupID,
		Name:           name,
		Season:         sub.Details.Season,
	})
	if err != nil {
		return err
	}
	claimed, err := s.store.BeginSYIngestTransfer(ctx, job, false)
	if err != nil {
		return err
	}
	if !claimed {
		return errSYTransferClaimed
	}
	_, pushErr := s.ptSvc.PushToQB(ctx, pt.PushToQBRequest{
		SiteID:      resource.PTSiteID,
		SiteName:    resource.PTSiteName,
		Title:       name,
		DownloadURL: resource.URL,
		SizeBytes:   resource.PTSizeBytes,
		TargetCID:   target,
	})
	state := "saved"
	if pushErr != nil {
		state = "rejected"
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	_ = s.store.FinishSYIngestTransfer(persist, job, "pending", state, "")
	if pushErr != nil {
		return pushErr
	}
	if s.log != nil {
		s.log.Info("skymedia", "订阅 #%d 已自动推送 PT 种子「%s」（%s %s）到 qBittorrent", sub.ID, name, resource.PTSiteName, resource.PTPromo)
	}
	return nil
}

// syPickAutoTransferVideo scans a 115 share (up to 3 levels deep), ignores ad txt/images/extras/trailers,
// and picks the single unambiguous feature video file for movie or single-episode subscriptions.
func syPickAutoTransferVideo(ctx context.Context, driver p115.Driver, code, password string, sub store.SYManagedSubscription) (p115.FileItem, bool) {
	type node struct {
		cid   string
		depth int
	}
	queue := []node{{cid: "0", depth: 0}}
	seenDir := map[string]bool{"0": true}
	var videos []p115.FileItem
	scanned := 0

	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		files, err := driver.ListShareFiles(ctx, code, password, cur.cid)
		if err != nil {
			return p115.FileItem{}, false
		}
		scanned += len(files)
		if scanned > 240 {
			return p115.FileItem{}, false
		}
		for _, f := range files {
			if !syDigits.MatchString(f.FileID) {
				continue
			}
			if f.IsDir {
				if cur.depth < 3 && !seenDir[f.FileID] && len(seenDir) < 20 {
					if syReSkipExtra.MatchString(f.Name) {
						continue
					}
					seenDir[f.FileID] = true
					queue = append(queue, node{cid: f.FileID, depth: cur.depth + 1})
				}
				continue
			}
			// Skip all non-video ad/junk files (.txt, .jpg, .png, .url, .html, .apk, etc.) and promo/trailer videos
			if !organizer.IsVideoFile(f.Name) || syReSkipExtra.MatchString(f.Name) {
				continue
			}
			videos = append(videos, f)
		}
	}
	if len(videos) == 0 {
		return p115.FileItem{}, false
	}

	// If subscription targets a specific episode (e.g. S01E05), pick that exact episode video
	if sub.Episode != "" {
		if m := syEpisode.FindStringSubmatch(sub.Episode); m != nil {
			wantS, _ := strconv.Atoi(m[1])
			wantE, _ := strconv.Atoi(m[2])
			var matched []p115.FileItem
			for _, v := range videos {
				if syEpisodeNumber(v.Name, wantS) == wantE {
					matched = append(matched, v)
				}
			}
			if len(matched) == 1 {
				return matched[0], true
			}
			return p115.FileItem{}, false
		}
	}

	if len(videos) == 1 {
		return videos[0], true
	}

	// Filter out tiny sample/ad clips (< 50MB) when a real feature video (>= 200MB) is present
	const minFeatureSize = 200 << 20
	const maxAdClipSize = 50 << 20
	hasLarge := false
	for _, v := range videos {
		if v.Size >= minFeatureSize {
			hasLarge = true
			break
		}
	}
	if hasLarge {
		filtered := videos[:0]
		for _, v := range videos {
			if v.Size == 0 || v.Size >= maxAdClipSize {
				filtered = append(filtered, v)
			}
		}
		videos = filtered
	}
	if len(videos) == 1 {
		return videos[0], true
	}

	// Apply subscription include/exclude keywords if multiple candidate videos remain
	if sub.Details.Include != "" || sub.Details.Exclude != "" {
		var kwMatched []p115.FileItem
		for _, v := range videos {
			if syKeywordMatch(v.Name, sub.Details.Include, sub.Details.Exclude) {
				kwMatched = append(kwMatched, v)
			}
		}
		if len(kwMatched) == 1 {
			return kwMatched[0], true
		}
		if len(kwMatched) > 1 {
			videos = kwMatched
		}
	}

	// If the largest video is clearly the main feature (>= 200MB and >= 3x larger than 2nd largest, e.g. feature + extras)
	sort.SliceStable(videos, func(i, j int) bool { return videos[i].Size > videos[j].Size })
	if len(videos) >= 2 && videos[0].Size >= minFeatureSize && videos[1].Size > 0 && videos[0].Size >= videos[1].Size*3 {
		return videos[0], true
	}
	return p115.FileItem{}, false
}

func (s *Server) syAutoTransferTarget(sub store.SYManagedSubscription) (int64, string, p115.Driver, error) {
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		return 0, "", nil, err
	}
	accountID, target := max(int64(1), cfg.AccountID), sub.Details.TargetCID
	if target == "" {
		target = strings.TrimSpace(cfg.SourceCID)
	}
	if target == "" || target == "0" {
		return 0, "", nil, errors.New("未配置 115 待整理目录，无法转存")
	}
	account, err := s.store.GetAccount(accountID)
	if err != nil {
		return 0, "", nil, errors.New("未配置自动整理使用的 115 账号")
	}
	if strings.TrimSpace(account.Cookie) == "" {
		return 0, "", nil, errors.New("115 分享转存需要该账号的 Cookie 通道")
	}
	driver, err := s.drivers.Get(accountID)
	if err != nil {
		return 0, "", nil, err
	}
	return accountID, target, driver, nil
}

func syResourceShareCodes(resourceURL, suppliedPassword string) (string, string) {
	code, password := syncengine.ParseShareLink(resourceURL)
	if normalized := normalizeSYSharePassword(suppliedPassword); normalized != "" {
		password = normalized
	}
	return code, password
}

func normalizeSYSharePassword(value string) string {
	value = strings.TrimSpace(value)
	if len(value) != 4 {
		return ""
	}
	_, password := syncengine.ParseShareLink("密码: " + value)
	return password
}
