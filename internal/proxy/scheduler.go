package proxy

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/model"
)

// PlaybackRequest encapsulates the context needed by the SkyProxy 4-tier scheduler.
type PlaybackRequest struct {
	ItemID         string
	FileName       string
	MediaPath      string
	SourceAcctID   int64
	SourcePickCode string
	EmbyUserID     string
	EmbyUsername   string
	ClientUA       string
	ClientIP       string
}

// PlaybackResult holds the resolved 302 CDN URL and observability metadata.
type PlaybackResult struct {
	DirectURL    string
	AccountLabel string
	Tier         string
	Detail       string
	TargetSubID  int64
}

type stickyEntry struct {
	workerID  int64
	expiresAt time.Time
}

type poolRuntime struct {
	mu            sync.Mutex
	activeLeases  map[int64]int // subAccountID -> inflight count
	stickyWorkers map[string]stickyEntry
	sourceRR      uint64

	l1Hits          atomic.Int64
	l2P2PHits       atomic.Int64
	l3SourceHits    atomic.Int64
	directCacheHits atomic.Int64
	blockedPreloads atomic.Int64
}

func newPoolRuntime() *poolRuntime {
	return &poolRuntime{
		activeLeases:  make(map[int64]int),
		stickyWorkers: make(map[string]stickyEntry),
	}
}

func (p *poolRuntime) acquireLease(subID int64) {
	p.mu.Lock()
	p.activeLeases[subID]++
	p.mu.Unlock()
}

func (p *poolRuntime) releaseLease(subID int64) {
	p.mu.Lock()
	if p.activeLeases[subID] > 1 {
		p.activeLeases[subID]--
	} else {
		delete(p.activeLeases, subID)
	}
	p.mu.Unlock()
}

func (p *poolRuntime) activeCount(subID int64) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.activeLeases[subID]
}

func (p *poolRuntime) SnapshotLeases() map[int64]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make(map[int64]int, len(p.activeLeases))
	for k, v := range p.activeLeases {
		out[k] = v
	}
	return out
}

func (p *poolRuntime) getSticky(key string) int64 {
	p.mu.Lock()
	defer p.mu.Unlock()
	if e, ok := p.stickyWorkers[key]; ok && time.Now().Before(e.expiresAt) {
		return e.workerID
	}
	return 0
}

func (p *poolRuntime) setSticky(key string, workerID int64, ttl time.Duration) {
	p.mu.Lock()
	if len(p.stickyWorkers) > 4000 {
		now := time.Now()
		for k, v := range p.stickyWorkers {
			if now.After(v.expiresAt) {
				delete(p.stickyWorkers, k)
			}
		}
	}
	p.stickyWorkers[key] = stickyEntry{workerID: workerID, expiresAt: time.Now().Add(ttl)}
	p.mu.Unlock()
}

func (p *poolRuntime) clearStickyForWorker(workerID int64) {
	p.mu.Lock()
	for k, v := range p.stickyWorkers {
		if v.workerID == workerID {
			delete(p.stickyWorkers, k)
		}
	}
	p.mu.Unlock()
}

// Stats returns combined SQLite + live runtime SkyProxy telemetry.
func (s *Service) Stats() *model.SkyProxyStats {
	st := s.store.GetSkyProxyStats()
	st.L1Hits = s.pool.l1Hits.Load()
	st.L2P2PHits = s.pool.l2P2PHits.Load()
	st.L3SourceHits = s.pool.l3SourceHits.Load()
	st.DirectCacheHits = s.pool.directCacheHits.Load()
	st.BlockedPreloads = s.pool.blockedPreloads.Load()
	return st
}

// ActiveLeases returns inflight concurrency counts per sub-account ID.
func (s *Service) ActiveLeases() map[int64]int {
	return s.pool.SnapshotLeases()
}

// ResolvePlayback executes the SkyProxy dual-mode hybrid pool + 4-tier rapid-upload resolution.
func (s *Service) ResolvePlayback(ctx context.Context, pcfg *model.ProxyConfig, req PlaybackRequest) (*PlaybackResult, error) {
	ttl := time.Duration(pcfg.CacheTTLSec) * time.Second
	if ttl <= 0 {
		ttl = 900 * time.Second
	}

	// Step 1: Resolve viewer record (if known)
	var eu *model.EmbyUser
	if req.EmbyUserID != "" {
		if found, err := s.store.GetEmbyUserByEmbyID(req.EmbyUserID); err == nil {
			eu = found
			if req.EmbyUsername == "" {
				req.EmbyUsername = found.Username
			}
		}
	}

	// Step 2: Select target sub-account (Personal bound 115 OR Public Worker Pool LB)
	var target *model.SubAccount
	var targetReason string
	var triedWorkers = make(map[int64]bool)

	if eu != nil && eu.SubAccountID > 0 {
		if sub, err := s.store.GetSubAccount(eu.SubAccountID); err == nil && isSubHealthy(sub, time.Now().Unix()) {
			target = sub
			if sub.PoolRole == "user" {
				targetReason = "个人自绑"
			} else {
				targetReason = "指定小号"
			}
		} else if err == nil {
			s.log.Warn("skyproxy", "用户 [%s] 绑定的 115 小号 [%s] 暂不可用 (status=%s)，检查降级策略",
				eu.Username, sub.Nickname, sub.HealthStatus)
		}
	}

	mainDirectWhitelisted := eu != nil && (eu.IsAdmin || eu.AllowMainDirect)
	canUseMainDirect := !pcfg.ForbidMainDirect || mainDirectWhitelisted

	// If a user is explicitly whitelisted for main 115 (or is Admin) and has no bound personal 115,
	// go straight to Step 4 (Main 115 direct play) instead of routing them through a public worker.
	allowWorkerPool := pcfg.EnableWorkerPool && (eu == nil || eu.AllowPoolFallback) && !mainDirectWhitelisted
	if target == nil && allowWorkerPool {
		if w := s.pickHealthyWorker(pcfg, eu, req.ClientIP, triedWorkers); w != nil {
			target = w
			targetReason = "公共小号池"
		}
	}

	// Step 3: Execute on chosen sub-account with automatic failover across Public Worker Pool
	if target != nil {
		for attempt := 0; attempt < 2; attempt++ {
			res, err := s.resolveOnSubAccount(ctx, pcfg, target, targetReason, req, ttl)
			if err == nil {
				return res, nil
			}
			// Classify failure & trigger L4 circuit breaker if needed
			s.handleSubAccountFailure(pcfg, target, err)
			triedWorkers[target.ID] = true

			// Failover to another healthy worker if allowed
			if allowWorkerPool {
				nextWorker := s.pickHealthyWorker(pcfg, eu, req.ClientIP, triedWorkers)
				if nextWorker != nil {
					s.log.Warn("skyproxy", "小号 [%s] 调度失败 (%v)，自动熔断切换至公共小号 [%s]",
						target.Nickname, err, nextWorker.Nickname)
					target = nextWorker
					targetReason = "公共小号池(熔断切换)"
					continue
				}
			}
			// If main direct play is forbidden for this user, return error immediately
			if !canUseMainDirect {
				return nil, fmt.Errorf("小号 [%s] 播放失败且已开启护主号模式: %w", target.Nickname, err)
			}
			s.log.Warn("skyproxy", "小号 [%s] 播放失败，回落主账号: %v", target.Nickname, err)
			break
		}
	} else if !canUseMainDirect {
		return nil, errors.New("已开启护主号保护（禁止主号直出 302），且当前无可用个人 115 或公共小号池节点；请先在 /portal 绑定个人 115 或联系管理员开通主号直链")
	}

	// Step 4: Main / source account direct play (reached when ForbidMainDirect == false OR user is whitelisted/admin)
	acctID := req.SourceAcctID
	if acctID <= 0 {
		acctID = pcfg.DefaultAcctID
	}
	if acctID <= 0 {
		acctID = 1
	}
	cacheKey := fmt.Sprintf("main:%d|%s|%s", acctID, req.SourcePickCode, req.ClientUA)
	if u, ok := s.directCache.Get(cacheKey); ok {
		s.pool.directCacheHits.Add(1)
		return &PlaybackResult{
			DirectURL:    u,
			AccountLabel: fmt.Sprintf("主账号#%d", acctID),
			Tier:         "直链缓存",
			Detail:       "主账号直链缓存命中",
		}, nil
	}

	val, err := s.flights.Do(cacheKey, func() (any, error) {
		drv, err := s.drivers.Get(acctID)
		if err != nil {
			return "", err
		}
		info, err := drv.GetDownloadURL(ctx, req.SourcePickCode, req.ClientUA)
		if err != nil {
			return "", err
		}
		s.directCache.Set(cacheKey, info.URL, ttl)
		return info.URL, nil
	})
	if err != nil {
		return nil, err
	}
	return &PlaybackResult{
		DirectURL:    val.(string),
		AccountLabel: fmt.Sprintf("主账号#%d", acctID),
		Tier:         "主号直连",
		Detail:       fmt.Sprintf("emby 302 [主账号#%d]", acctID),
	}, nil
}

func (s *Service) resolveOnSubAccount(
	ctx context.Context,
	pcfg *model.ProxyConfig,
	target *model.SubAccount,
	reason string,
	req PlaybackRequest,
	ttl time.Duration,
) (*PlaybackResult, error) {
	sg, ok := s.drivers.(SubAccountDriverGetter)
	if !ok {
		return nil, errors.New("driver manager does not support sub-accounts")
	}

	// Fast memory direct-link cache hit (0 API calls)
	memKey := fmt.Sprintf("sub:%d|%s|%s", target.ID, req.SourcePickCode, req.ClientUA)
	if u, ok := s.directCache.Get(memKey); ok {
		s.pool.directCacheHits.Add(1)
		return &PlaybackResult{
			DirectURL:    u,
			AccountLabel: fmt.Sprintf("%s:%s", reason, target.Nickname),
			Tier:         "直链缓存",
			Detail:       fmt.Sprintf("%s [%s] 直链内存缓存命中", reason, target.Nickname),
			TargetSubID:  target.ID,
		}, nil
	}

	// Singleflight coalescing prevents concurrent bursts from running duplicate rapid uploads
	flightKey := fmt.Sprintf("resolve:sub:%d|%s|%s", target.ID, req.SourcePickCode, req.ClientUA)
	val, err := s.flights.Do(flightKey, func() (any, error) {
		// Re-check cache inside singleflight
		if u, ok := s.directCache.Get(memKey); ok {
			s.pool.directCacheHits.Add(1)
			return &PlaybackResult{
				DirectURL:    u,
				AccountLabel: fmt.Sprintf("%s:%s", reason, target.Nickname),
				Tier:         "直链缓存",
				Detail:       fmt.Sprintf("%s [%s] 并发合并缓存命中", reason, target.Nickname),
				TargetSubID:  target.ID,
			}, nil
		}

		s.pool.acquireLease(target.ID)
		defer s.pool.releaseLease(target.ID)

		drv, err := sg.GetSubAccount(target.ID)
		if err != nil {
			return nil, err
		}

		// Legacy non-SkyProxy mode or driver stub without RapidDriver
		rapidDrv, hasRapid := drv.(p115.RapidDriver)
		if !pcfg.SkyProxyEnabled || !hasRapid {
			info, err := drv.GetDownloadURL(ctx, req.SourcePickCode, req.ClientUA)
			if err != nil {
				return nil, err
			}
			s.directCache.Set(memKey, info.URL, ttl)
			s.store.IncrementSubAccountHit(target.ID)
			return &PlaybackResult{
				DirectURL:    info.URL,
				AccountLabel: fmt.Sprintf("%s:%s", reason, target.Nickname),
				Tier:         "直连小号",
				Detail:       fmt.Sprintf("%s [%s] 直连取链", reason, target.Nickname),
				TargetSubID:  target.ID,
			}, nil
		}

		// --- SkyProxy 4-Tier Acceleration Flow ---
		// Resolve file fingerprint (SHA1, FileSize, FileName) via SkyFind pool
		fp, err := s.resolveFingerprint(ctx, pcfg, req)
		if err != nil || fp == nil || fp.SHA1 == "" || fp.FileSize <= 0 {
			// If SHA1 metadata cannot be fetched, attempt direct pickcode on target as last resort
			info, derr := drv.GetDownloadURL(ctx, req.SourcePickCode, req.ClientUA)
			if derr != nil {
				if err != nil {
					return nil, fmt.Errorf("获取文件 SHA1 失败(%v)且小号直取失败: %w", err, derr)
				}
				return nil, derr
			}
			s.directCache.Set(memKey, info.URL, ttl)
			s.store.IncrementSubAccountHit(target.ID)
			return &PlaybackResult{
				DirectURL:    info.URL,
				AccountLabel: fmt.Sprintf("%s:%s", reason, target.Nickname),
				Tier:         "直连小号",
				Detail:       fmt.Sprintf("%s [%s] 无SHA1回退直取", reason, target.Nickname),
				TargetSubID:  target.ID,
			}, nil
		}

		// L1: Check if target sub-account ALREADY has this SHA1 in its cache registry
		if cached, cerr := s.store.FindAccountCacheFile("sub", target.ID, fp.SHA1); cerr == nil && cached.PickCode != "" {
			info, derr := drv.GetDownloadURL(ctx, cached.PickCode, req.ClientUA)
			if derr == nil && info != nil && info.URL != "" {
				s.store.TouchAccountCacheFile(cached.ID)
				s.store.IncrementSubAccountHit(target.ID)
				s.directCache.Set(memKey, info.URL, ttl)
				s.pool.l1Hits.Add(1)
				return &PlaybackResult{
					DirectURL:    info.URL,
					AccountLabel: fmt.Sprintf("%s:%s", reason, target.Nickname),
					Tier:         "L1-自身命中",
					Detail:       fmt.Sprintf("L1 极速命中 [%s:%s] 缓存直链", reason, target.Nickname),
					TargetSubID:  target.ID,
				}, nil
			}
			if p115.IsRateLimitError(derr) || p115.IsAuthError(derr) {
				return nil, derr
			}
			// File may have been deleted manually on 115 -> evict stale cache record & re-rapid-upload
			_ = s.store.DeleteAccountCacheFile(cached.ID)
		}

		// Ensure /SkyStrm_Cache folder CID exists on target 115 account
		cacheCID := strings.TrimSpace(target.CacheCID)
		if cacheCID == "" {
			dirName := pcfg.CacheDirName
			if dirName == "" {
				dirName = "SkyStrm_Cache"
			}
			cid, merr := rapidDrv.EnsureDir(ctx, "0", dirName)
			if merr != nil {
				return nil, fmt.Errorf("初始化小号缓存目录 /%s 失败: %w", dirName, merr)
			}
			cacheCID = cid
			target.CacheCID = cid
			_ = s.store.UpdateSubAccountCacheCID(target.ID, cid)
		}

		// L2 (P2P Mutual-Aid / Worker Pool) + L3 (Source Pool Fallback) Range SHA1 Provider
		tierUsed := "L2-极速秒传"
		helperDesc := "无需二次校验(直接秒传)"
		rangeFn := func(rctx context.Context, signRange string) (string, error) {
			// L2: Try P2P peers / worker pool accounts that already hold this SHA1
			if pcfg.EnableP2PRapid {
				peers, _ := s.store.ListPeersHoldingSHA1(fp.SHA1, target.ID, time.Now().Unix())
				for _, peer := range peers {
					pDrv, perr := sg.GetSubAccount(peer.AccountID)
					if perr != nil {
						continue
					}
					rpDrv, ok := pDrv.(p115.RapidDriver)
					if !ok {
						continue
					}
					val, serr := rpDrv.FetchRangeSHA1(rctx, peer.PickCode, signRange)
					if serr == nil && val != "" {
						tierUsed = "L2-P2P秒传"
						helperDesc = fmt.Sprintf("P2P互助节点(小号#%d)", peer.AccountID)
						return val, nil
					}
				}
			}

			// L3: Load-balance across healthy Source Pool (extra source sub-accounts + main source accounts)
			val, srcLabel, serr := s.fetchRangeFromSourcePool(rctx, pcfg, fp, signRange)
			if serr != nil {
				return "", serr
			}
			tierUsed = "L3-源盘秒传"
			helperDesc = fmt.Sprintf("源盘兜底(%s)", srcLabel)
			return val, nil
		}

		upRes, uerr := rapidDrv.RapidUpload(ctx, cacheCID, fp.FileName, fp.FileSize, fp.SHA1, fp.PreID, rangeFn)
		if uerr != nil {
			return nil, fmt.Errorf("秒传至 [%s] 失败: %w", target.Nickname, uerr)
		}

		// Record cached file for future L1 self-hits, L2 P2P mutual aid, and LRU cleanup
		_ = s.store.UpsertAccountCacheFile(&model.AccountCacheFile{
			AccountKind: "sub",
			AccountID:   target.ID,
			SHA1:        fp.SHA1,
			FileSize:    fp.FileSize,
			FileName:    fp.FileName,
			PickCode:    upRes.PickCode,
			FileID:      upRes.FileID,
			CacheCID:    cacheCID,
		})

		info, derr := drv.GetDownloadURL(ctx, upRes.PickCode, req.ClientUA)
		if derr != nil {
			return nil, fmt.Errorf("秒传成功但小号 [%s] 获取直链失败: %w", target.Nickname, derr)
		}

		s.directCache.Set(memKey, info.URL, ttl)
		s.store.IncrementSubAccountHit(target.ID)
		if tierUsed == "L3-源盘秒传" {
			s.pool.l3SourceHits.Add(1)
		} else {
			s.pool.l2P2PHits.Add(1)
		}

		return &PlaybackResult{
			DirectURL:    info.URL,
			AccountLabel: fmt.Sprintf("%s:%s", reason, target.Nickname),
			Tier:         tierUsed,
			Detail:       fmt.Sprintf("%s -> [%s:%s] (%s)", tierUsed, reason, target.Nickname, helperDesc),
			TargetSubID:  target.ID,
		}, nil
	})
	if err != nil {
		return nil, err
	}
	return val.(*PlaybackResult), nil
}

// resolveFingerprint resolves (sha1, file_size, file_name, preid) via SkyFind local pool -> file_index -> live 115 lookup.
func (s *Service) resolveFingerprint(ctx context.Context, pcfg *model.ProxyConfig, req PlaybackRequest) (*model.SHA1PoolItem, error) {
	if req.SourcePickCode != "" {
		if item, err := s.store.FindSHA1PoolByPickCode(req.SourcePickCode); err == nil && item.SHA1 != "" && item.FileSize > 0 {
			if item.FileName == "" && req.FileName != "" {
				item.FileName = req.FileName
			}
			return item, nil
		}
		if fi, err := s.store.FindFileIndexByPickCode(req.SourcePickCode); err == nil && fi.SHA1 != "" && fi.Size > 0 {
			item := &model.SHA1PoolItem{
				PickCode:          fi.PickCode,
				FileID:            fi.FileID,
				SourceAccountID:   fi.AccountID,
				SourceAccountKind: "main",
				FileName:          fi.Name,
				FileSize:          fi.Size,
				SHA1:              strings.ToUpper(fi.SHA1),
				MediaPath:         fi.RelPath,
			}
			_ = s.store.UpsertSHA1Pool(item)
			return item, nil
		}
	}

	// Fallback: live 1-call metadata lookup via Source account (perfect for SkyStrm STRMs not yet in file_index!)
	if req.SourcePickCode == "" {
		return nil, errors.New("missing source pickcode")
	}
	acctID := req.SourceAcctID
	if acctID <= 0 {
		acctID = pcfg.DefaultAcctID
	}
	if acctID <= 0 {
		acctID = 1
	}
	drv, err := s.drivers.Get(acctID)
	if err != nil {
		return nil, err
	}
	rDrv, ok := drv.(p115.RapidDriver)
	if !ok {
		return nil, errors.New("source driver does not support metadata lookup")
	}
	meta, err := rDrv.GetFileInfoByPickCode(ctx, req.SourcePickCode)
	if err != nil {
		return nil, err
	}
	name := meta.Name
	if name == "" {
		name = req.FileName
	}
	item := &model.SHA1PoolItem{
		PickCode:          req.SourcePickCode,
		FileID:            meta.FileID,
		SourceAccountID:   acctID,
		SourceAccountKind: "main",
		FileName:          name,
		FileSize:          meta.Size,
		SHA1:              strings.ToUpper(meta.SHA1),
		MediaPath:         req.MediaPath,
	}
	_ = s.store.UpsertSHA1Pool(item)
	return item, nil
}

// fetchRangeFromSourcePool load-balances Range SHA1 checks across extra source sub-accounts and main accounts.
func (s *Service) fetchRangeFromSourcePool(ctx context.Context, pcfg *model.ProxyConfig, fp *model.SHA1PoolItem, signRange string) (string, string, error) {
	type srcCandidate struct {
		kind     string
		id       int64
		label    string
		pickcode string
	}
	var cands []srcCandidate

	// 1. Extra source sub-accounts that have cached or mirrored this file
	if extras, err := s.store.ListSubAccountsByRole("source"); err == nil && len(extras) > 0 {
		now := time.Now().Unix()
		for _, ex := range extras {
			if !isSubHealthy(&ex, now) {
				continue
			}
			pc := fp.PickCode
			if cf, err := s.store.FindAccountCacheFile("sub", ex.ID, fp.SHA1); err == nil && cf.PickCode != "" {
				pc = cf.PickCode
			}
			cands = append(cands, srcCandidate{
				kind:     "sub",
				id:       ex.ID,
				label:    "扩展源盘:" + ex.Nickname,
				pickcode: pc,
			})
		}
	}

	// 2. Primary source account owning the file
	mainID := fp.SourceAccountID
	if mainID <= 0 {
		mainID = pcfg.DefaultAcctID
	}
	if mainID <= 0 {
		mainID = 1
	}
	cands = append(cands, srcCandidate{
		kind:     "main",
		id:       mainID,
		label:    fmt.Sprintf("主源盘#%d", mainID),
		pickcode: fp.PickCode,
	})

	// Round-robin starting offset across candidates when multiple sources exist
	startIdx := 0
	if len(cands) > 1 {
		startIdx = int(atomic.AddUint64(&s.pool.sourceRR, 1) % uint64(len(cands)))
	}

	sg, hasSub := s.drivers.(SubAccountDriverGetter)
	var lastErr error
	for i := 0; i < len(cands); i++ {
		c := cands[(startIdx+i)%len(cands)]
		var drv p115.Driver
		var err error
		if c.kind == "sub" && hasSub {
			drv, err = sg.GetSubAccount(c.id)
		} else {
			drv, err = s.drivers.Get(c.id)
		}
		if err != nil {
			lastErr = err
			continue
		}
		rDrv, ok := drv.(p115.RapidDriver)
		if !ok {
			continue
		}
		val, err := rDrv.FetchRangeSHA1(ctx, c.pickcode, signRange)
		if err == nil && val != "" {
			return val, c.label, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("没有可用的源盘节点响应 Range SHA1 校验")
	}
	return "", "", lastErr
}

// pickHealthyWorker selects a Public Worker Pool sub-account using Sticky Session first,
// then least-loaded healthy worker (lowest active leases -> lowest hit count).
func (s *Service) pickHealthyWorker(pcfg *model.ProxyConfig, eu *model.EmbyUser, clientIP string, exclude map[int64]bool) *model.SubAccount {
	workers, err := s.store.ListPoolEligibleSubAccounts(pcfg.AutoPoolUserVIP)
	if err != nil || len(workers) == 0 {
		return nil
	}
	now := time.Now().Unix()
	stickyKey := clientIPOnly(clientIP)
	if eu != nil && eu.EmbyUserID != "" {
		stickyKey = "u:" + eu.EmbyUserID
	}

	// Build map of healthy available workers
	healthy := make([]model.SubAccount, 0, len(workers))
	byID := make(map[int64]*model.SubAccount, len(workers))
	for i := range workers {
		w := &workers[i]
		if exclude[w.ID] || !isSubHealthy(w, now) {
			continue
		}
		healthy = append(healthy, *w)
		byID[w.ID] = &healthy[len(healthy)-1]
	}
	if len(healthy) == 0 {
		return nil
	}

	// 1. Sticky Session preference (keeps a viewer on the same 115 worker to prevent multi-IP hopping)
	stickyID := s.pool.getSticky(stickyKey)
	if stickyID == 0 && eu != nil && eu.LastWorkerID > 0 {
		stickyID = eu.LastWorkerID
	}
	if stickyID > 0 {
		if w, ok := byID[stickyID]; ok {
			if s.pool.activeCount(w.ID) < w.MaxConcurrency {
				s.pool.setSticky(stickyKey, w.ID, time.Duration(pcfg.StickySessionSec)*time.Second)
				return w
			}
		}
	}

	// 2. Least-loaded healthy worker (lowest active leases, then lowest cumulative hit_count)
	var best *model.SubAccount
	bestScore := int64(1<<62 - 1)
	for i := range healthy {
		w := &healthy[i]
		active := s.pool.activeCount(w.ID)
		// Heavily penalize workers at or above concurrency cap, but still allow if all are busy
		overCap := int64(0)
		if active >= w.MaxConcurrency {
			overCap = 1_000_000_000
		}
		score := overCap + int64(active)*100_000 + w.HitCount
		if best == nil || score < bestScore {
			best = w
			bestScore = score
		}
	}
	if best != nil {
		s.pool.setSticky(stickyKey, best.ID, time.Duration(pcfg.StickySessionSec)*time.Second)
		if eu != nil && eu.EmbyUserID != "" && eu.LastWorkerID != best.ID {
			s.store.SetEmbyUserLastWorker(eu.EmbyUserID, best.ID)
		}
	}
	return best
}

func (s *Service) handleSubAccountFailure(pcfg *model.ProxyConfig, sub *model.SubAccount, err error) {
	if sub == nil || err == nil {
		return
	}
	now := time.Now().Unix()
	if p115.IsAuthError(err) {
		_ = s.store.UpdateSubAccountHealth(sub.ID, "expired", 0, err.Error())
		s.pool.clearStickyForWorker(sub.ID)
		s.log.Error("skyproxy", "115 小号 [%s] 凭据已失效，已自动标记为 expired: %v", sub.Nickname, err)
		return
	}
	if p115.IsRateLimitError(err) {
		cd := int64(pcfg.CooldownSec)
		if cd <= 0 {
			cd = 180
		}
		_ = s.store.UpdateSubAccountHealth(sub.ID, "cooldown", now+cd, err.Error())
		s.pool.clearStickyForWorker(sub.ID)
		s.log.Warn("skyproxy", "115 小号 [%s] 触发 429/风控，已熔断冷却 %d 秒: %v", sub.Nickname, cd, err)
		return
	}
	// Transient error: record last error without permanently expiring account
	_ = s.store.UpdateSubAccountHealth(sub.ID, sub.HealthStatus, sub.CooldownUntil, err.Error())
}

func isSubHealthy(sub *model.SubAccount, nowUnix int64) bool {
	if sub == nil || !sub.Enabled {
		return false
	}
	if sub.HealthStatus == "expired" || sub.HealthStatus == "disabled" {
		return false
	}
	if sub.CooldownUntil > nowUnix {
		return false
	}
	return true
}
