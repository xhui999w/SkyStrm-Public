package pt

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"skystrm/internal/model"
)

var (
	trStopWait           = 2 * time.Second
	trVerifyPollInterval = 2 * time.Second
	trVerifyTimeout      = 15 * time.Minute
)

// resolveTRDownloadDir determines the target download-dir in Transmission for a torrent
// downloaded by qBittorrent WITHOUT moving or copying any files on disk.
func resolveTRDownloadDir(jobSavePath, qbSavePath, trSavePath string) string {
	js := strings.TrimSpace(jobSavePath)
	qs := strings.TrimSpace(qbSavePath)
	ts := strings.TrimSpace(trSavePath)
	if js != "" {
		if qs != "" && ts != "" {
			mapped := MapLocalPath(js, qs, ts)
			if mapped != "" {
				return mapped
			}
		}
		if ts != "" && qs == "" {
			return ts
		}
		return js
	}
	return ts
}

func (s *Service) enqueueTRTransfer(jobID int64) {
	s.transferMu.Lock()
	if s.transferring[jobID] {
		s.transferMu.Unlock()
		return
	}
	s.transferring[jobID] = true
	s.transferMu.Unlock()

	go func() {
		defer func() {
			s.transferMu.Lock()
			delete(s.transferring, jobID)
			s.transferMu.Unlock()
		}()
		s.transferSem <- struct{}{}
		defer func() { <-s.transferSem }()
		s.runTransferJobToTR(s.baseCtx(), jobID)
	}()
}

// TransferJobToTR queues a manual (or retry) qB -> Transmission seeding transfer for a completed job.
// It NEVER moves files on disk and NEVER deletes local resources from qB.
func (s *Service) TransferJobToTR(ctx context.Context, jobID int64) error {
	job, err := s.store.GetPTDownloadJob(jobID)
	if err != nil {
		return err
	}
	if job.Status == "cleaned" {
		return errors.New("该任务已清理，无法转种到 Transmission")
	}
	if job.SeedingClient == "tr" && job.TRTransferStatus == "done" {
		return errors.New("该任务已在 Transmission 保种中")
	}
	if job.Progress < 0.999 {
		return errors.New("该任务在 qBittorrent 中尚未下载完成，请等待 100% 后再转种")
	}
	cfg, err := s.store.GetPTConfig()
	if err != nil || cfg == nil {
		return errors.New("读取 PT 配置失败")
	}
	if strings.TrimSpace(cfg.TRURL) == "" {
		return errors.New("尚未配置 Transmission RPC 地址，请先前往「PT 与下载器配置」填写")
	}
	if strings.TrimSpace(cfg.QBURL) == "" {
		return errors.New("尚未配置 qBittorrent 地址")
	}

	job.TRTransferStatus = "transferring"
	job.TRTransferMsg = "已加入 TR 转种队列，等待导出种子并校验…"
	if err := s.store.UpdatePTDownloadJob(job); err != nil {
		return err
	}
	s.enqueueTRTransfer(job.ID)
	return nil
}

func (s *Service) runTransferJobToTR(ctx context.Context, jobID int64) {
	job, err := s.store.GetPTDownloadJob(jobID)
	if err != nil || job == nil {
		return
	}

	cfg, err := s.store.GetPTConfig()
	if err != nil || cfg == nil {
		s.markTRTransferFailed(job, "读取 PT 配置失败")
		return
	}
	if strings.TrimSpace(cfg.TRURL) == "" {
		s.markTRTransferFailed(job, "未配置 Transmission RPC 地址")
		return
	}
	if strings.TrimSpace(cfg.QBURL) == "" {
		s.markTRTransferFailed(job, "未配置 qBittorrent 地址")
		return
	}

	qb := NewQBClient(cfg.QBURL, cfg.QBUsername, cfg.QBPassword)
	tr := NewTRClient(cfg.TRURL, cfg.TRUsername, cfg.TRPassword)

	// 1. Locate torrent in qBittorrent & confirm 100% complete
	torrents, err := qb.ListTorrents(ctx, "", "")
	if err != nil {
		s.markTRTransferFailed(job, "查询 qBittorrent 种子失败: "+err.Error())
		return
	}
	var qbTor *QBTorrentInfo
	for i := range torrents {
		t := &torrents[i]
		if job.TorrentHash != "" && strings.EqualFold(t.Hash, job.TorrentHash) {
			qbTor = t
			break
		}
		if job.Title != "" && strings.EqualFold(strings.TrimSpace(t.Name), strings.TrimSpace(job.Title)) {
			qbTor = t
			break
		}
	}
	if qbTor == nil {
		s.markTRTransferFailed(job, "在 qBittorrent 中未找到该种子，无法导出转种")
		return
	}
	hash := strings.ToLower(strings.TrimSpace(qbTor.Hash))
	if job.TorrentHash == "" {
		job.TorrentHash = hash
	}
	if qbTor.SavePath != "" {
		job.SavePath = qbTor.SavePath
	}
	if qbTor.Progress < 0.9999 {
		s.markTRTransferFailed(job, fmt.Sprintf("qBittorrent 中尚未下载完成（当前 %.1f%%），暂不转种", qbTor.Progress*100))
		return
	}

	// 2. Export original .torrent from qB (fallback to site download URL if export unsupported)
	job.TRTransferStatus = "transferring"
	job.TRTransferMsg = "正在从 qB 导出原始种子文件…"
	_ = s.store.UpdatePTDownloadJob(job)

	torrentBytes, exportErr := qb.ExportTorrent(ctx, hash)
	if exportErr != nil {
		if strings.TrimSpace(job.DownloadURL) != "" {
			var site *model.PTSite
			if job.SiteID > 0 {
				site, _ = s.store.GetPTSite(job.SiteID)
			}
			var ferr error
			_, torrentBytes, ferr = DownloadTorrentBytes(ctx, site, job.DownloadURL, s.globalProxyURL())
			if ferr != nil {
				s.markTRTransferFailed(job, fmt.Sprintf("从 qB 导出种子失败(%v)，且重新拉取种子失败(%v)", exportErr, ferr))
				return
			}
		} else {
			s.markTRTransferFailed(job, "从 qB 导出种子失败: "+exportErr.Error())
			return
		}
	}

	// Compute TR download-dir without moving any file on disk
	trDir := resolveTRDownloadDir(qbTor.SavePath, cfg.QBSavePath, cfg.TRSavePath)
	if trDir == "" {
		if info, serr := tr.SessionGet(ctx); serr == nil && info != nil {
			trDir = strings.TrimSpace(info.DownloadDir)
		}
	}

	// Track state for safe rollback if anything fails after stopping qB
	qbStopped := false
	trAddedByUs := false
	trHash := hash

	rollback := func(reason string) {
		if trAddedByUs && trHash != "" {
			// STRICTLY deleteLocalData=false — NEVER delete local resources!
			if rerr := tr.RemoveTorrent(ctx, []any{trHash}, false); rerr != nil && s.log != nil {
				s.log.Warn("pt", "转种回滚：从 TR 移除未校验种子失败 [%s]: %v", job.Title, rerr)
			}
		}
		if qbStopped {
			if serr := qb.StartTorrents(ctx, []string{hash}); serr != nil && s.log != nil {
				s.log.Warn("pt", "转种回滚：恢复 qB 原种做种失败 [%s]: %v", job.Title, serr)
			}
		}
		s.markTRTransferFailed(job, reason)
	}

	// 3. Pause/stop in qB FIRST so PT tracker never sees simultaneous dual-client announces
	if err := qb.StopTorrents(ctx, []string{hash}); err != nil {
		s.markTRTransferFailed(job, "暂停 qB 原种失败（为防双端汇报已中止转种）: "+err.Error())
		return
	}
	qbStopped = true
	if s.log != nil {
		s.log.Info("pt", "开始转种到 TR [%s]：已暂停 qB 原种，目标目录 %s（原文件不移动）", job.Title, trDir)
	}
	select {
	case <-ctx.Done():
		rollback("转种任务被取消，已恢复 qB 保种")
		return
	case <-time.After(trStopWait):
	}

	// 4. Add .torrent to Transmission in PAUSED state so it never starts downloading before verifying
	var labels []string
	if strings.TrimSpace(cfg.TRLabels) != "" {
		labels = []string{cfg.TRLabels}
	}
	addedHash, duplicate, err := tr.AddTorrentBytesEx(ctx, torrentBytes, trDir, true, labels)
	if err != nil {
		rollback("推送种子到 Transmission 失败（已恢复 qB 保种）: " + err.Error())
		return
	}
	if addedHash != "" {
		trHash = addedHash
	}
	trAddedByUs = !duplicate

	// 5. Force location (move=false) so Transmission bypasses incomplete-dir and checks trDir directly,
	// then trigger TR hash verification against existing in-place resources.
	job.TRTransferMsg = fmt.Sprintf("种子已推入 TR（目录 %s），正在自动校验资源…", trDir)
	_ = s.store.UpdatePTDownloadJob(job)

	if trDir != "" {
		if err := tr.SetLocation(ctx, []any{trHash}, trDir, false); err != nil {
			rollback("设置 Transmission 资源目录失败（已回滚恢复 qB 保种）: " + err.Error())
			return
		}
	}

	if err := tr.VerifyTorrent(ctx, []any{trHash}); err != nil {
		rollback("触发 Transmission 校验失败（已回滚恢复 qB 保种）: " + err.Error())
		return
	}

	// 6. Poll TR until verification finishes
	deadline := time.Now().Add(trVerifyTimeout)
	seenChecking := false
	idlePolls := 0
	var lastTor *TRTorrentInfo
	var lastMsgSave time.Time

	for {
		if time.Now().After(deadline) {
			rollback("Transmission 校验超时（超过 15 分钟），已移除 TR 任务并恢复 qB 保种")
			return
		}
		select {
		case <-ctx.Done():
			rollback("转种校验被取消，已恢复 qB 保种")
			return
		case <-time.After(trVerifyPollInterval):
		}

		list, lerr := tr.ListTorrents(ctx, []string{trHash})
		if lerr != nil {
			rollback("轮询 Transmission 校验状态失败（已恢复 qB 保种）: " + lerr.Error())
			return
		}
		if len(list) == 0 {
			rollback("在 Transmission 中未查询到刚添加的种子，已恢复 qB 保种")
			return
		}
		cur := list[0]
		lastTor = &cur

		// status 1 = check-wait, 2 = checking
		if cur.Status == 1 || cur.Status == 2 {
			seenChecking = true
			idlePolls = 0
			if time.Since(lastMsgSave) >= 4*time.Second {
				lastMsgSave = time.Now()
				job.TRTransferMsg = fmt.Sprintf("TR 正在校验资源 (%.0f%%)…", cur.RecheckProgress*100)
				_ = s.store.UpdatePTDownloadJob(job)
			}
			continue
		}

		// Verification completed if we already saw checking, or percentDone is 100%, or 2 consecutive non-checking polls elapsed
		idlePolls++
		if cur.PercentDone >= 0.9999 || seenChecking || idlePolls >= 2 {
			break
		}
	}

	if lastTor == nil || lastTor.PercentDone < 0.9999 {
		pct := 0.0
		errHint := ""
		if lastTor != nil {
			pct = lastTor.PercentDone * 100
			if strings.TrimSpace(lastTor.ErrorString) != "" {
				errHint = " · " + strings.TrimSpace(lastTor.ErrorString)
			}
		}
		rollback(fmt.Sprintf("TR 校验未通过（仅 %.1f%%，目录 %s 下未匹配到完整资源%s），已移除 TR 任务并恢复 qB 保种", pct, trDir, errHint))
		return
	}

	// 7. Verification is 100% — start seeding in TR!
	if err := tr.StartTorrent(ctx, []any{trHash}); err != nil {
		rollback("TR 校验 100% 通过但启动做种失败（已恢复 qB 保种）: " + err.Error())
		return
	}

	// 8. Remove torrent from qBittorrent with deleteFiles=FALSE (NEVER delete local resources!)
	qbDelNote := ""
	if err := qb.DeleteTorrents(ctx, []string{hash}, false); err != nil {
		qbDelNote = fmt.Sprintf("（注意：自动移除 qB 原种失败: %v，请手动在 qB 中仅删种不删文件）", err)
		if s.log != nil {
			s.log.Warn("pt", "转种到 TR 成功但移除 qB 原种失败 [%s]: %v", job.Title, err)
		}
	}

	now := time.Now()
	job.SeedingClient = "tr"
	job.TRTransferStatus = "done"
	job.TRTransferredAt = &now
	if job.Status != "cleaned" {
		job.Status = "seeding"
	}
	job.TRTransferMsg = fmt.Sprintf("TR 校验 100%% 通过并开始保种（目录 %s，qB 已仅删种保留资源）%s", trDir, qbDelNote)
	_ = s.store.UpdatePTDownloadJob(job)

	if s.log != nil {
		s.log.Info("pt", "转种到 TR 成功 [%s]：TR 校验 100%% 已开始保种，qB 已仅删种不删资源（目录 %s）%s", job.Title, trDir, qbDelNote)
	}
}

func (s *Service) markTRTransferFailed(job *model.PTDownloadJob, reason string) {
	job.TRTransferStatus = "failed"
	job.TRTransferMsg = reason
	_ = s.store.UpdatePTDownloadJob(job)
	if s.log != nil {
		s.log.Error("pt", "转种到 TR 失败 [%s]: %s", job.Title, reason)
	}
}
