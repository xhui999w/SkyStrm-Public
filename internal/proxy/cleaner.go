package proxy

import (
	"context"
	"fmt"
	"time"
)

// StartCleaner runs the periodic background LRU cache eviction job for sub-accounts and user accounts.
func (s *Service) StartCleaner(ctx context.Context) {
	go func() {
		// Initial short delay so startup stays snappy on low-RAM NAS
		timer := time.NewTimer(2 * time.Minute)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
				s.runLRUCleanPass(ctx)
				interval := 30 * time.Minute
				if pcfg, err := s.store.GetProxyConfig(); err == nil && pcfg.LRUCleanIntervalMin > 0 {
					interval = time.Duration(pcfg.LRUCleanIntervalMin) * time.Minute
				}
				timer.Reset(interval)
			}
		}
	}()
}

func (s *Service) runLRUCleanPass(ctx context.Context) {
	subs, err := s.store.ListAllSubAccounts()
	if err != nil {
		return
	}
	for _, sub := range subs {
		if !sub.Enabled || sub.PoolRole == "source" {
			continue
		}
		if sub.MaxCacheGB <= 0 && sub.MaxCacheFiles <= 0 {
			continue
		}
		deleted, freed, err := s.CleanSubAccountCache(ctx, sub.ID, false)
		if err != nil {
			s.log.Warn("skyproxy", "LRU 清理小号 [%s] 缓存失败: %v", sub.Nickname, err)
		} else if deleted > 0 {
			s.log.Info("skyproxy", "LRU 自动清理小号 [%s] 缓存 %d 个文件，释放 %.2f GB",
				sub.Nickname, deleted, float64(freed)/(1024*1024*1024))
		}
	}
}

// CleanSubAccountCache evicts expired/excess cached files on a sub-account (or all cached files if forceAll=true).
func (s *Service) CleanSubAccountCache(ctx context.Context, subID int64, forceAll bool) (int, int64, error) {
	sub, err := s.store.GetSubAccount(subID)
	if err != nil {
		return 0, 0, err
	}
	files, err := s.store.ListAccountCacheFilesForLRU("sub", subID)
	if err != nil || len(files) == 0 {
		return 0, 0, err
	}

	var totalBytes int64
	for _, f := range files {
		totalBytes += f.FileSize
	}
	maxBytes := int64(sub.MaxCacheGB) * 1024 * 1024 * 1024
	maxFiles := sub.MaxCacheFiles

	var toDeleteIDs []string
	var toDeleteRowIDs []int64
	var freedBytes int64
	remainCount := len(files)
	remainBytes := totalBytes

	for _, f := range files {
		needEvict := forceAll
		if !needEvict && maxFiles > 0 && remainCount > maxFiles {
			needEvict = true
		}
		if !needEvict && maxBytes > 0 && remainBytes > maxBytes {
			needEvict = true
		}
		if !needEvict {
			break
		}
		if f.FileID != "" {
			toDeleteIDs = append(toDeleteIDs, f.FileID)
		}
		toDeleteRowIDs = append(toDeleteRowIDs, f.ID)
		freedBytes += f.FileSize
		remainCount--
		remainBytes -= f.FileSize
	}

	if len(toDeleteRowIDs) == 0 {
		return 0, 0, nil
	}

	if sg, ok := s.drivers.(SubAccountDriverGetter); ok && len(toDeleteIDs) > 0 {
		if drv, err := sg.GetSubAccount(subID); err == nil {
			if err := drv.DeleteFiles(ctx, toDeleteIDs); err != nil {
				return 0, 0, fmt.Errorf("删除 115 缓存文件失败: %w", err)
			}
			if pcfg, perr := s.store.GetProxyConfig(); perr == nil && pcfg.AutoCleanRecycle {
				_ = drv.CleanRecycleBin(ctx, sub.RecyclePassword)
			}
		}
	}

	for _, rowID := range toDeleteRowIDs {
		_ = s.store.DeleteAccountCacheFile(rowID)
	}
	return len(toDeleteRowIDs), freedBytes, nil
}
