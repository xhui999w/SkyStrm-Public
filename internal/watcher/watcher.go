package watcher

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"

	"github.com/fsnotify/fsnotify"
)

type DriverGetter interface {
	Get(accountID int64) (p115.Driver, error)
}

type UploadRecord struct {
	Time      time.Time `json:"time"`
	FileName  string    `json:"file_name"`
	LocalPath string    `json:"local_path"`
	RemoteCID string    `json:"remote_cid"`
	Size      int64     `json:"size"`
	Status    string    `json:"status"` // "success" | "failed"
	Detail    string    `json:"detail"`
}

type StatusSnapshot struct {
	Running       bool           `json:"running"`
	WatchDir      string         `json:"watch_dir"`
	WatchedDirs   int            `json:"watched_dirs"`
	UploadedCount int            `json:"uploaded_count"`
	RecentUploads []UploadRecord `json:"recent_uploads"`
}

var (
	reEmbyExactImage = regexp.MustCompile(`(?i)^(?:poster|folder|cover|default|fanart|backdrop\d*|banner|clearlogo|logo|clearart|disc|discart|thumb|landscape|season(?:\d{1,2}|-all|-specials)-(?:poster|banner|fanart|landscape|thumb))\.(?:jpg|jpeg|png|webp)$`)
	reEmbyStemImage  = regexp.MustCompile(`(?i)^.+-(?:poster|fanart|backdrop\d*|banner|clearlogo|logo|clearart|disc|discart|thumb|landscape)\.(?:jpg|jpeg|png|webp)$`)
)

// IsStandardEmbyImage checks whether a filename follows standard Emby media artwork conventions.
func IsStandardEmbyImage(fileName string) bool {
	base := filepath.Base(strings.TrimSpace(fileName))
	if base == "" {
		return false
	}
	return reEmbyExactImage.MatchString(base) || reEmbyStemImage.MatchString(base)
}

// ValidateWatchPath verifies that watchDir is empty (disabled) or equals/resides within fullLocalDir.
func ValidateWatchPath(watchDir, fullLocalDir string) error {
	w := strings.TrimSpace(watchDir)
	if w == "" {
		return nil
	}
	f := strings.TrimSpace(fullLocalDir)
	if f == "" {
		return fmt.Errorf("请先在「全量同步」中设置本地媒体库目录")
	}
	cleanW := filepath.Clean(w)
	cleanF := filepath.Clean(f)
	if absW, err := filepath.Abs(cleanW); err == nil {
		cleanW = absW
	}
	if absF, err := filepath.Abs(cleanF); err == nil {
		cleanF = absF
	}
	if strings.EqualFold(cleanW, cleanF) {
		return nil
	}
	rel, err := filepath.Rel(cleanF, cleanW)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("监控路径必须是全量同步本地媒体库目录 (%s) 或其子目录", filepath.Clean(f))
	}
	return nil
}

type Service struct {
	store   *store.Store
	drivers DriverGetter
	log     *logger.Hub

	mu            sync.Mutex
	cancel        context.CancelFunc
	running       bool
	watchDir      string
	watchedDirs   int
	uploadedCount int
	uploaded      map[string]string // filePath -> last uploaded sha1
	recent        []UploadRecord
}

func NewService(st *store.Store, drivers DriverGetter, log *logger.Hub) *Service {
	return &Service{
		store:    st,
		drivers:  drivers,
		log:      log,
		uploaded: make(map[string]string),
		recent:   make([]UploadRecord, 0, 50),
	}
}

func (s *Service) IsRunning() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.running
}

func (s *Service) Status() StatusSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	recs := make([]UploadRecord, len(s.recent))
	copy(recs, s.recent)
	return StatusSnapshot{
		Running:       s.running,
		WatchDir:      s.watchDir,
		WatchedDirs:   s.watchedDirs,
		UploadedCount: s.uploadedCount,
		RecentUploads: recs,
	}
}

func (s *Service) Start(parentCtx context.Context) error {
	s.Stop()
	cfg, err := s.store.GetWatcherConfig()
	if err != nil {
		return err
	}
	watchDir := strings.TrimSpace(cfg.WatchDir)
	if !cfg.Enabled || watchDir == "" {
		s.log.Info("watcher", "Emby 媒体图片监控上传未启用（监控路径为空）")
		return nil
	}

	fullCfg, err := s.store.GetFullSyncConfig()
	if err != nil {
		return err
	}
	if err := ValidateWatchPath(watchDir, fullCfg.LocalDir); err != nil {
		return err
	}
	if err := os.MkdirAll(watchDir, 0o755); err != nil {
		return err
	}

	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}

	dirCount := 0
	_ = filepath.WalkDir(watchDir, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			if fw.Add(p) == nil {
				dirCount++
			}
		}
		return nil
	})

	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.cancel = cancel
	s.running = true
	s.watchDir = watchDir
	s.watchedDirs = dirCount
	s.mu.Unlock()

	debounce := time.Duration(cfg.DebounceSec) * time.Second
	if debounce <= 0 {
		debounce = 3 * time.Second
	}

	s.log.Info("watcher", "Emby 媒体图片监控上传已启动: dir=%s (已监听 %d 个目录)", watchDir, dirCount)

	go func() {
		defer func() {
			_ = fw.Close()
			s.mu.Lock()
			s.running = false
			s.watchedDirs = 0
			s.mu.Unlock()
		}()

		timers := make(map[string]*time.Timer)
		var tmu sync.Mutex

		schedule := func(filePath string) {
			tmu.Lock()
			defer tmu.Unlock()
			if tm, ok := timers[filePath]; ok {
				tm.Reset(debounce)
				return
			}
			timers[filePath] = time.AfterFunc(debounce, func() {
				tmu.Lock()
				delete(timers, filePath)
				tmu.Unlock()
				s.handleFile(ctx, cfg, fullCfg, filePath)
			})
		}

		for {
			select {
			case <-ctx.Done():
				tmu.Lock()
				for _, tm := range timers {
					tm.Stop()
				}
				tmu.Unlock()
				return
			case ev, ok := <-fw.Events:
				if !ok {
					return
				}
				if ev.Op&(fsnotify.Create|fsnotify.Write|fsnotify.Rename) == 0 {
					continue
				}
				if fi, err := os.Stat(ev.Name); err == nil && fi.IsDir() {
					if fw.Add(ev.Name) == nil {
						s.mu.Lock()
						s.watchedDirs++
						s.mu.Unlock()
					}
					continue
				}
				if IsStandardEmbyImage(ev.Name) {
					schedule(ev.Name)
				}
			case err, ok := <-fw.Errors:
				if !ok {
					return
				}
				s.log.Warn("watcher", "fsnotify 错误: %v", err)
			}
		}
	}()
	return nil
}

func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.running = false
	s.watchedDirs = 0
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) handleFile(ctx context.Context, cfg *model.WatcherConfig, fullCfg *model.FullSyncConfig, fullPath string) {
	f, err := os.Open(fullPath)
	if err != nil {
		return
	}
	defer f.Close()

	st, err := f.Stat()
	if err != nil || st.IsDir() || st.Size() == 0 {
		return
	}

	h := sha1.New()
	if _, err := io.Copy(h, f); err != nil {
		return
	}
	sum := hex.EncodeToString(h.Sum(nil))

	s.mu.Lock()
	if s.uploaded[fullPath] == sum {
		s.mu.Unlock()
		return
	}
	s.mu.Unlock()

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return
	}

	parentCID := s.resolveRemoteParentCID(fullCfg, fullPath)
	fileName := filepath.Base(fullPath)
	if parentCID == "" {
		s.recordUpload(UploadRecord{
			Time:      time.Now(),
			FileName:  fileName,
			LocalPath: fullPath,
			Size:      st.Size(),
			Status:    "failed",
			Detail:    "未在全量同步索引中匹配到对应的 115 云端目录",
		})
		s.log.Warn("watcher", "跳过上传 %s: 未找到对应的 115 云端目录", fileName)
		return
	}

	acctID := cfg.AccountID
	if acctID <= 0 {
		acctID = fullCfg.AccountID
	}
	drv, err := s.drivers.Get(acctID)
	if err != nil {
		s.recordUpload(UploadRecord{
			Time:      time.Now(),
			FileName:  fileName,
			LocalPath: fullPath,
			RemoteCID: parentCID,
			Size:      st.Size(),
			Status:    "failed",
			Detail:    err.Error(),
		})
		s.log.Error("watcher", "获取 115 驱动失败: %v", err)
		return
	}
	if err := drv.UploadFile(ctx, parentCID, fileName, f, st.Size(), sum); err != nil {
		s.recordUpload(UploadRecord{
			Time:      time.Now(),
			FileName:  fileName,
			LocalPath: fullPath,
			RemoteCID: parentCID,
			Size:      st.Size(),
			Status:    "failed",
			Detail:    err.Error(),
		})
		s.log.Warn("watcher", "上传 Emby 图片失败 (%s): %v", fileName, err)
		return
	}

	s.mu.Lock()
	s.uploaded[fullPath] = sum
	s.uploadedCount++
	s.mu.Unlock()

	s.recordUpload(UploadRecord{
		Time:      time.Now(),
		FileName:  fileName,
		LocalPath: fullPath,
		RemoteCID: parentCID,
		Size:      st.Size(),
		Status:    "success",
		Detail:    "已上传至 115 目录 CID=" + parentCID,
	})
	s.log.Info("watcher", "已上传 Emby 媒体图片到 115 (CID=%s): %s", parentCID, fileName)
}

func (s *Service) recordUpload(rec UploadRecord) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.recent = append([]UploadRecord{rec}, s.recent...)
	if len(s.recent) > 50 {
		s.recent = s.recent[:50]
	}
}

func (s *Service) resolveRemoteParentCID(fullCfg *model.FullSyncConfig, fullPath string) string {
	rel, err := filepath.Rel(filepath.Clean(fullCfg.LocalDir), filepath.Dir(fullPath))
	if err != nil {
		return ""
	}
	relSlash := filepath.ToSlash(rel)
	if relSlash == "." || relSlash == "" {
		return fullCfg.RemoteCID
	}
	if fi, err := s.store.FindFileIndexByTaskAndRelPath(syncengine.FullSyncTaskID, path.Clean(relSlash)); err == nil && fi.IsDir {
		return fi.FileID
	}
	return ""
}
