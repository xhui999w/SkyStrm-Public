package p115

import (
	"context"
	"io"
	"sync"

	"skystrm/internal/model"
)

type FileItem struct {
	FileID   string `json:"file_id"`
	ParentID string `json:"parent_id"`
	PickCode string `json:"pickcode"`
	Name     string `json:"name"`
	Size     int64  `json:"size"`
	SHA1     string `json:"sha1"`
	ThumbURL string `json:"thumb_url"`
	IsDir    bool   `json:"is_dir"`
	ModTime  int64  `json:"mod_time"`
}

type LifeEventType string

const (
	EventAdd    LifeEventType = "add"
	EventMove   LifeEventType = "move"
	EventRename LifeEventType = "rename"
	EventDelete LifeEventType = "delete"
)

type LifeEvent struct {
	ID         string        `json:"id"`
	Type       LifeEventType `json:"type"`
	FileID     string        `json:"file_id"`
	ParentID   string        `json:"parent_id"`
	PickCode   string        `json:"pickcode"`
	FileName   string        `json:"file_name"`
	Size       int64         `json:"size"`
	SHA1       string        `json:"sha1"`
	ThumbURL   string        `json:"thumb_url"`
	IsDir      bool          `json:"is_dir"`
	UpdateTime int64         `json:"update_time"`
}

type DownloadInfo struct {
	URL     string            `json:"url"`
	Headers map[string]string `json:"headers,omitempty"`
}

// RangeSHA1Func computes the uppercase hex SHA-1 for a byte range "start-end" (inclusive)
// when 115 rapid upload requests secondary verification (status=7 / ErrImportNeedCheck).
type RangeSHA1Func func(ctx context.Context, signRange string) (string, error)

// RapidUploadResult holds the created file's pickcode/file_id on the target 115 account.
type RapidUploadResult struct {
	FileID   string
	PickCode string
	FileName string
	FileSize int64
	SHA1     string
}

// RapidDriver extends Driver with SkyProxy-grade rapid upload, metadata lookup, and Range SHA1 helpers.
type RapidDriver interface {
	Driver
	GetFileInfoByPickCode(ctx context.Context, pickcode string) (*FileItem, error)
	EnsureDir(ctx context.Context, parentCID, dirName string) (string, error)
	FetchRangeSHA1(ctx context.Context, pickcode string, rangeExpr string) (string, error)
	RapidUpload(ctx context.Context, targetCID, fileName string, fileSize int64, sha1Hex, preID string, rangeFn RangeSHA1Func) (*RapidUploadResult, error)
}

// FastSyncDriver extends Driver with SkyStrm-grade flat recursive file listing (show_dir=0).
type FastSyncDriver interface {
	Driver
	ListFilesFlatByType(ctx context.Context, cid string, fileType int, onPage func(items []FileItem, total int) error) error
}

// Driver abstracts 115 Open API and Cookie/Web API channels.
type Driver interface {
	ListFiles(ctx context.Context, cid string) ([]FileItem, error)
	ListShareFiles(ctx context.Context, shareCode, receiveCode, cid string) ([]FileItem, error)
	ReceiveShareFile(ctx context.Context, shareCode, receiveCode, fileID, targetCID string) (string, error)
	GetDirPath(ctx context.Context, cid string) (string, error)
	GetDownloadURL(ctx context.Context, pickcode string, userAgent string) (*DownloadInfo, error)
	DownloadBytes(ctx context.Context, rawURL string, headers map[string]string) ([]byte, error)
	ListLifeEvents(ctx context.Context, since int64) ([]LifeEvent, int64, error)
	Mkdir(ctx context.Context, parentCID, name string) (string, error)
	Move(ctx context.Context, fileIDs []string, targetCID string) error
	Rename(ctx context.Context, fileID, newName string) error
	DeleteFiles(ctx context.Context, fileIDs []string) error
	CleanRecycleBin(ctx context.Context, password string) error
	UploadFile(ctx context.Context, parentCID, fileName string, r io.Reader, size int64, sha1Hex string) error
	AddOfflineTask(ctx context.Context, urls []string, saveCID string) error
	CreateShare(ctx context.Context, fileIDs []string) (*ShareResult, error)
	TestAuth(ctx context.Context) (string, error)
}

type AccountProvider interface {
	GetAccount(id int64) (*model.Account, error)
	SaveAccount(a *model.Account) error
	GetSubAccount(id int64) (*model.SubAccount, error)
}

// Manager caches per-account and per-sub-account 115 drivers so rate limiters are shared cleanly.
type Manager struct {
	mu         sync.RWMutex
	store      AccountProvider
	clients    map[int64]*Client
	subClients map[int64]*Client
}

func NewManager(store AccountProvider) *Manager {
	return &Manager{
		store:      store,
		clients:    make(map[int64]*Client),
		subClients: make(map[int64]*Client),
	}
}

func (m *Manager) Get(accountID int64) (Driver, error) {
	m.mu.RLock()
	if c, ok := m.clients[accountID]; ok {
		m.mu.RUnlock()
		return c, nil
	}
	m.mu.RUnlock()

	acct, err := m.store.GetAccount(accountID)
	if err != nil {
		return nil, err
	}
	c := NewClient(acct, m.store)
	m.mu.Lock()
	m.clients[accountID] = c
	m.mu.Unlock()
	return c, nil
}

func (m *Manager) GetSubAccount(subID int64) (Driver, error) {
	m.mu.RLock()
	if c, ok := m.subClients[subID]; ok {
		m.mu.RUnlock()
		return c, nil
	}
	m.mu.RUnlock()

	sub, err := m.store.GetSubAccount(subID)
	if err != nil {
		return nil, err
	}
	mode := model.DriverModeCookie
	switch sub.Type {
	case "openapi":
		mode = model.DriverModeOpenAPI
	case "hybrid":
		mode = model.DriverModeHybrid
	}
	acct := &model.Account{
		ID:           sub.ID,
		Name:         sub.Nickname,
		Mode:         mode,
		AccessToken:  sub.AccessToken,
		RefreshToken: sub.RefreshToken,
		Cookie:       sub.Cookie,
		UserAgent:    sub.UserAgent,
		RateLimitQPS: sub.RateLimitQPS,
		Enabled:      sub.Enabled,
	}
	c := NewClient(acct, nil)
	m.mu.Lock()
	m.subClients[subID] = c
	m.mu.Unlock()
	return c, nil
}

func (m *Manager) Invalidate(accountID int64) {
	m.mu.Lock()
	delete(m.clients, accountID)
	m.mu.Unlock()
}

func (m *Manager) InvalidateSubAccount(subID int64) {
	m.mu.Lock()
	delete(m.subClients, subID)
	m.mu.Unlock()
}
