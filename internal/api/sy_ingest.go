package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

type syIngestFileView struct {
	ID      int64  `json:"id"`
	Name    string `json:"name"`
	Stage   string `json:"stage"`
	Message string `json:"message,omitempty"`
	Retry   string `json:"retry,omitempty"`
}

func (s *Server) trackSYIngest(ctx context.Context, driver p115.Driver, sub store.SYManagedSubscription, accountID int64, target, code, password string, file p115.FileItem, episode int) (store.SYIngestTransfer, error) {
	job, err := s.store.EnsureSYIngestTransfer(ctx, store.SYIngestTransfer{
		SubscriptionID: sub.ID, AccountID: accountID, TargetCID: target, ShareCode: code, ReceiveCode: password,
		FileID: file.FileID, Name: file.Name, Size: file.Size, SHA1: file.SHA1, Season: sub.Details.Season, Episode: episode,
	})
	if err != nil {
		return job, err
	}
	return job, s.receiveSYIngest(ctx, driver, job, false)
}

func (s *Server) receiveSYIngest(ctx context.Context, driver p115.Driver, job store.SYIngestTransfer, retry bool) error {
	claimed, err := s.store.BeginSYIngestTransfer(ctx, job, retry)
	if err != nil {
		return err
	}
	if !claimed {
		return errSYTransferClaimed
	}

	var receiveErr error
	if receiver, ok := driver.(interface {
		ReceiveSharedItem(context.Context, string, string, string, string) error
	}); ok {
		receiveErr = receiver.ReceiveSharedItem(ctx, job.ShareCode, job.ReceiveCode, job.FileID, job.TargetCID)
	} else {
		_, receiveErr = driver.ReceiveShareFile(ctx, job.ShareCode, job.ReceiveCode, job.FileID, job.TargetCID)
	}
	state, receivedID := "saved", ""
	if receiveErr == nil {
		// A successful response prevents another transfer even if the new file is not visible yet.
		receivedID, _ = syReceivedFile(ctx, driver, job)
	} else {
		state = "unconfirmed"
		var rejected *p115.ShareReceiveRejected
		if errors.As(receiveErr, &rejected) {
			state = "rejected"
		}
	}
	persist, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.store.FinishSYIngestTransfer(persist, job, "pending", state, receivedID); err != nil {
		return errors.New("转存结果未写入，请先核对 115 目标目录")
	}
	switch state {
	case "saved":
		return nil
	case "rejected":
		return errors.New("115 拒绝转存，请检查分享是否有效后重试")
	default:
		return errors.New("115 未确认转存结果，请先核对 115 目标目录")
	}
}

func syReceivedFile(ctx context.Context, driver p115.Driver, job store.SYIngestTransfer) (string, error) {
	if job.Name == "" || job.Size <= 0 {
		return "", nil
	}
	files, err := driver.ListFiles(ctx, job.TargetCID)
	if err != nil {
		return "", err
	}
	var match string
	for _, file := range files {
		if !file.IsDir && syDigits.MatchString(file.FileID) && file.Name == job.Name && file.Size == job.Size &&
			(job.SHA1 == "" || strings.EqualFold(file.SHA1, job.SHA1)) {
			if match != "" {
				return "", nil
			}
			match = file.FileID
		}
	}
	return match, nil
}

func (s *Server) handleSYIngestProgress(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, err := s.findSYSubscription(ctx, r.PathValue("id"))
	if err != nil {
		syProblem(w, http.StatusNotFound, err)
		return
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	inLibrary, err := s.sySubscriptionInLibrary(ctx, full.LocalDir, sub)
	if err != nil {
		writeErr(w, err)
		return
	}
	searchError, err := s.store.SYSearchError(ctx, sub.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	jobs, err := s.store.ListSYIngestTransfers(ctx, sub.ID)
	if err != nil {
		writeErr(w, err)
		return
	}
	files := make([]syIngestFileView, 0, len(jobs))
	for _, job := range jobs {
		view, err := s.syIngestFile(ctx, full.LocalDir, job)
		if err != nil {
			writeErr(w, err)
			return
		}
		files = append(files, view)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"checked_at": sub.CheckedAt, "matches": sub.Matches, "search_error": searchError,
		"in_library": inLibrary, "files": files,
	})
}

func (s *Server) syIngestFile(ctx context.Context, root string, job store.SYIngestTransfer) (syIngestFileView, error) {
	view := syIngestFileView{ID: job.ID, Name: job.Name, Stage: job.State}
	status, reason, local, err := s.store.SYIngestEvidence(ctx, job, syncengine.FullSyncTaskID)
	if err != nil {
		return view, err
	}
	if sySTRMExists(root, local) {
		view.Stage = "strm"
		return view, nil
	}
	switch status {
	case "done":
		view.Stage = "organized"
		view.Retry = "sync"
		return view, nil
	case "failed":
		view.Stage, view.Message, view.Retry = "organize_failed", reason, "organize"
		return view, nil
	case "existed":
		view.Stage, view.Message = "existed", "整理时发现已有同级或更高画质"
		return view, nil
	}
	switch job.State {
	case "saved":
		if job.ReceivedID != "" {
			view.Retry = "organize"
		}
	case "rejected":
		view.Message, view.Retry = "115 拒绝转存", "receive"
	case "unconfirmed":
		view.Message, view.Retry = "115 未确认转存结果", "check"
	case "pending":
		if time.Now().Unix()-job.UpdatedAt > 120 {
			view.Message, view.Retry = "转存处理中断，可核对目标目录", "check"
		}
	}
	return view, nil
}

func (s *Server) handleSYIngestRetry(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sub, err := s.findSYSubscription(ctx, r.PathValue("id"))
	if err != nil {
		syProblem(w, http.StatusNotFound, err)
		return
	}
	jobID, err := strconv.ParseInt(r.PathValue("transfer"), 10, 64)
	if err != nil || jobID <= 0 {
		syProblem(w, http.StatusBadRequest, errors.New("转存记录编号无效"))
		return
	}
	job, err := s.store.GetSYIngestTransfer(ctx, jobID, sub.ID)
	if errors.Is(err, sql.ErrNoRows) {
		syProblem(w, http.StatusNotFound, errors.New("转存记录不存在"))
		return
	}
	if err != nil {
		writeErr(w, err)
		return
	}
	if err := s.retrySYIngest(ctx, sub, job); err != nil {
		syProblem(w, http.StatusConflict, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) retrySYIngest(ctx context.Context, sub store.SYManagedSubscription, job store.SYIngestTransfer) error {
	organize, err := s.store.GetOrganizeConfig()
	if err != nil {
		return err
	}
	target := sub.Details.TargetCID
	if target == "" {
		target = strings.TrimSpace(organize.SourceCID)
	}
	if job.TargetCID != target || job.AccountID != max(int64(1), organize.AccountID) || job.Season != sub.Details.Season {
		return errors.New("订阅或转存目录已变更，请按当前配置重新搜索")
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		return err
	}
	view, err := s.syIngestFile(ctx, full.LocalDir, job)
	if err != nil {
		return err
	}
	switch view.Retry {
	case "organize", "sync":
		return s.retrySYIngestLibrary(ctx, job, view.Retry)
	case "check", "receive":
		driver, err := s.drivers.Get(job.AccountID)
		if err != nil {
			return errors.New("115 账号暂不可用")
		}
		receivedID, err := syReceivedFile(ctx, driver, job)
		if err != nil {
			return errors.New("无法核对 115 目标目录，请稍后重试")
		}
		if receivedID != "" {
			return s.store.FinishSYIngestTransfer(ctx, job, job.State, "saved", receivedID)
		}
		if view.Retry == "receive" {
			return s.receiveSYIngest(ctx, driver, job, true)
		}
		return errors.New("目标目录未找到可确认的文件。请先核对 115 的转存记录，避免重复转存")
	}
	return errors.New("当前步骤无需重试")
}

func (s *Server) retrySYIngestLibrary(ctx context.Context, job store.SYIngestTransfer, stage string) error {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		return err
	}
	if job.ReceivedID == "" || full.AccountID != job.AccountID || full.RemoteCID == "" || full.RemoteCID == "0" || full.LocalDir == "" {
		return errors.New("当前文件和媒体库目录尚未确认")
	}
	if stage == "sync" {
		return s.syncEng.RetryConfiguredFile(ctx, job.AccountID, full.RemoteCID, full.LocalDir, job.ReceivedID)
	}
	summary, err := s.orgSvc.RunConfiguredFileOrganize(ctx, job.AccountID, job.TargetCID, full.RemoteCID, job.ReceivedID)
	if err != nil {
		return err
	}
	if summary.Failed > 0 {
		return errors.New(summary.LastError)
	}
	if summary.Organized == 0 && summary.Existed == 0 {
		return errors.New("该文件未整理，请核对文件类型和识别规则")
	}
	return nil
}
