package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/organizer"
	"skystrm/internal/store"
)

var syEpisodeRangeSuffix = regexp.MustCompile(`(?i)^(?:[ ._]*[-~–+][ ._]*E?|[ ._]*E)[0-9]{1,4}(?:$|[ ._-])`)

func syPackEpisode(name string, season int) int {
	base := syStripMediaExt(name)
	matches := syEpisode.FindAllStringSubmatchIndex(base, 2)
	if len(matches) > 0 {
		if len(matches) != 1 || syEpisodeRangeSuffix.MatchString(base[matches[0][1]:]) {
			return 0
		}
		return syEpisodeNumber(base, season)
	}
	return syEpisodeNumber(name, season)
}

func syPackEpisodeInDir(name, dirName string, season int) int {
	if ep := syPackEpisode(name, season); ep > 0 {
		return ep
	}
	// If filename has no explicit season marker (e.g. "第01集.mp4" inside "Season 2" or "第二季"),
	// honor the parent folder's explicit season when it matches the target season!
	if season > 1 && syExplicitSeason(dirName) == season {
		base := syStripMediaExt(name)
		if syEpisode.FindStringSubmatch(base) == nil && syExplicitSeason(base) == 0 {
			return syEpisodeNumber(name, 1)
		}
	}
	return 0
}

type sySeasonCandidate struct {
	Episode int    `json:"episode"`
	Name    string `json:"name"`
	Status  string `json:"status,omitempty"`
	file    p115.FileItem
}

// syPlanSeasonPack selects only individual video files with one unambiguous missing episode.
func syPlanSeasonPack(ctx context.Context, driver p115.Driver, code, password string, season int, missing map[int]bool) ([]sySeasonCandidate, error) {
	type dirNode struct {
		cid  string
		name string
	}
	queue := []dirNode{{cid: "0", name: ""}}
	seen := map[string]bool{"0": true}
	byEpisode := make(map[int][]sySeasonCandidate)
	fileIDs := make(map[string]bool)
	fileCount := 0
	for len(queue) > 0 {
		cur := queue[0]
		queue = queue[1:]
		files, err := driver.ListShareFiles(ctx, code, password, cur.cid)
		if err != nil {
			return nil, err
		}
		fileCount += len(files)
		if fileCount > 1200 {
			return nil, errors.New("分享文件过多，请使用单季分享或手动选择")
		}
		for _, file := range files {
			if !syDigits.MatchString(file.FileID) {
				continue
			}
			if file.IsDir {
				if !seen[file.FileID] {
					if len(seen) >= 60 {
						return nil, errors.New("分享目录过多，请使用单季分享或手动选择")
					}
					seen[file.FileID] = true
					queue = append(queue, dirNode{cid: file.FileID, name: file.Name})
				}
				continue
			}
			if fileIDs[file.FileID] || !organizer.IsVideoFile(file.Name) {
				continue
			}
			fileIDs[file.FileID] = true
			episode := syPackEpisodeInDir(file.Name, cur.name, season)
			if missing[episode] {
				byEpisode[episode] = append(byEpisode[episode], sySeasonCandidate{Episode: episode, Name: file.Name, file: file})
			}
		}
	}
	plan := make([]sySeasonCandidate, 0, len(byEpisode))
	for episode, candidates := range byEpisode {
		if len(candidates) == 1 {
			plan = append(plan, candidates[0])
		} else {
			plan = append(plan, sySeasonCandidate{Episode: episode, Name: fmt.Sprintf("第 %d 集有 %d 个候选文件", episode, len(candidates)), Status: "ambiguous"})
		}
	}
	sort.Slice(plan, func(i, j int) bool { return plan[i].Episode < plan[j].Episode })
	return plan, nil
}

func (s *Server) syPendingSeasonTransfer(ctx context.Context, sub store.SYManagedSubscription, accountID int64, target string, missing map[int]bool) error {
	jobs, err := s.store.ListSYIngestTransfers(ctx, sub.ID)
	if err != nil {
		return err
	}
	for _, job := range jobs {
		if job.Season != sub.Details.Season || job.AccountID != accountID || job.TargetCID != target {
			continue
		}
		switch job.State {
		case "saved", "pending", "unconfirmed":
			delete(missing, job.Episode)
		}
	}
	return nil
}

func (s *Server) syApplySeasonPlan(ctx context.Context, driver p115.Driver, sub store.SYManagedSubscription, accountID int64, target, code, password string, plan []sySeasonCandidate, missing map[int]bool) int {
	saved := 0
	for i := range plan {
		item := &plan[i]
		if item.Status == "ambiguous" {
			continue
		}
		if ctx.Err() != nil {
			item.Status = "waiting"
			continue
		}
		job, err := s.trackSYIngest(ctx, driver, sub, accountID, target, code, password, item.file, item.Episode)
		switch {
		case err == nil:
			item.Status = "saved"
			delete(missing, item.Episode)
			saved++
		case errors.Is(err, errSYTransferClaimed):
			item.Status = "claimed"
			if job.State == "saved" || job.State == "pending" || job.State == "unconfirmed" {
				delete(missing, item.Episode)
			}
		default:
			item.Status = "failed"
		}
	}
	return saved
}

func (s *Server) handleSYSeasonTransfer(w http.ResponseWriter, r *http.Request) {
	var input struct {
		URL      string `json:"url"`
		Password string `json:"password"`
		Apply    bool   `json:"apply"`
	}
	if err := decodeSY(w, r, &input, 4096); err != nil {
		syProblem(w, http.StatusBadRequest, err)
		return
	}
	input.URL = strings.TrimSpace(input.URL)
	if !syValid115ShareURL(input.URL) {
		syProblem(w, http.StatusBadRequest, errors.New("请填写有效的 115 直链分享"))
		return
	}
	code, password := syResourceShareCodes(input.URL, input.Password)
	if input.Password != "" && normalizeSYSharePassword(input.Password) == "" {
		syProblem(w, http.StatusBadRequest, errors.New("115 提取码格式无效"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	sub, err := s.findSYSubscription(ctx, r.PathValue("id"))
	if err != nil {
		syProblem(w, http.StatusNotFound, err)
		return
	}
	if sub.Details.Season <= 0 || sub.Details.Provider != "115" {
		syProblem(w, http.StatusBadRequest, errors.New("请先将本订阅设为 115 按季追更"))
		return
	}
	if len(sub.Airings) == 0 || time.Since(time.UnixMilli(sub.ScheduleUpdatedAt)) >= 24*time.Hour {
		sub.Airings, err = s.refreshSYSeason(ctx, sub, time.Now())
		if err != nil {
			syProblem(w, http.StatusConflict, err)
			return
		}
	}
	full, err := s.store.GetFullSyncConfig()
	if err != nil {
		writeErr(w, err)
		return
	}
	if full.LocalDir == "" || full.RemoteCID == "" {
		syProblem(w, http.StatusConflict, errors.New("请先设置 STRM 媒体库和输出目录"))
		return
	}
	available, err := s.sySeasonInLibrary(ctx, full.LocalDir, sub)
	if err != nil {
		writeErr(w, err)
		return
	}
	missing := missingSYAirings(sub.Airings, available, time.Now().Format(syDayFormat))
	accountID, target, driver, err := s.syAutoTransferTarget(sub)
	if err != nil {
		syProblem(w, http.StatusConflict, err)
		return
	}
	if err := s.syPendingSeasonTransfer(ctx, sub, accountID, target, missing); err != nil {
		writeErr(w, err)
		return
	}
	plan := []sySeasonCandidate{}
	missingCount := len(missing)
	if missingCount > 0 {
		plan, err = syPlanSeasonPack(ctx, driver, code, password, sub.Details.Season, missing)
		if err != nil {
			syProblem(w, http.StatusBadGateway, errors.New("读取整季分享失败，请检查链接、提取码和目录大小"))
			return
		}
	}
	saved := 0
	if input.Apply {
		saved = s.syApplySeasonPlan(ctx, driver, sub, accountID, target, code, password, plan, missing)
		if saved > 0 {
			s.scheduleSYPostTransfer(target, "整季按缺集转存完成")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": plan, "saved": saved, "missing": missingCount, "season": sub.Details.Season})
}

func syResourceLooksLikeTitle(note, title string) bool {
	return strings.Contains(strings.ToLower(note), strings.ToLower(title))
}
