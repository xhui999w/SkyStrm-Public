package store

import (
	"strings"
	"time"

	"skystrm/internal/model"
)

func DefaultCoreConfig() *model.CoreConfig {
	return &model.CoreConfig{
		ID:               1,
		CookieFilePath:   "./data/115-cookies.txt",
		CookieDeviceType: "ios",
		EnableOpenAPI:    true,
		OpenAPIAppID:     "",
		APIIntervalSec:   1.0,
		STRMBaseURL:      "http://127.0.0.1:9527",
		STRMFormat:       "pick_code_name",
		STRMKeepExt:      true,
		STRMExistMode:    "skip",
		TMDBAPIDomain:    "https://api.themoviedb.org",
		TMDBImageDomain:  "https://image.tmdb.org",
		TMDBAPIKey:       "",
		TMDBLanguage:     "zh-CN",
		HTTPProxy:        "",
		EmbyPathRules:    "",
		EmbyPathStyle:    "unix",
		EmbyRefreshOn:    true,
		EmbyWebhookToken: "skystrm",
		EmbyNotifyOn:     true,
		EmbySyncDelete:   false,
	}
}

func (s *Store) GetCoreConfig() (*model.CoreConfig, error) {
	var c model.CoreConfig
	var enOpen, keepExt, embyRef, embyNotif, embyDel int
	err := s.db.QueryRow(`SELECT id,cookie_file_path,cookie_device_type,enable_openapi,openapi_app_id,api_interval_sec,account_info_text,strm_base_url,strm_format,strm_keep_ext,strm_exist_mode,tmdb_api_domain,tmdb_image_domain,tmdb_api_key,tmdb_language,http_proxy,emby_path_rules,emby_path_style,emby_refresh_on,emby_webhook_token,emby_notify_on,emby_sync_delete,updated_at FROM core_config WHERE id=1`).
		Scan(&c.ID, &c.CookieFilePath, &c.CookieDeviceType, &enOpen, &c.OpenAPIAppID, &c.APIIntervalSec, &c.AccountInfoText, &c.STRMBaseURL, &c.STRMFormat, &keepExt, &c.STRMExistMode, &c.TMDBAPIDomain, &c.TMDBImageDomain, &c.TMDBAPIKey, &c.TMDBLanguage, &c.HTTPProxy, &c.EmbyPathRules, &c.EmbyPathStyle, &embyRef, &c.EmbyWebhookToken, &embyNotif, &embyDel, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.EnableOpenAPI = enOpen == 1
	c.STRMKeepExt = keepExt == 1
	c.EmbyRefreshOn = embyRef == 1
	c.EmbyNotifyOn = embyNotif == 1
	c.EmbySyncDelete = embyDel == 1
	return &c, nil
}

func (s *Store) SaveCoreConfig(c *model.CoreConfig) error {
	def := DefaultCoreConfig()
	if strings.TrimSpace(c.CookieFilePath) == "" {
		c.CookieFilePath = def.CookieFilePath
	}
	if strings.TrimSpace(c.CookieDeviceType) == "" {
		c.CookieDeviceType = def.CookieDeviceType
	}
	if c.APIIntervalSec < 0 {
		c.APIIntervalSec = 0
	}
	if strings.TrimSpace(c.STRMFormat) == "" {
		c.STRMFormat = def.STRMFormat
	}
	if strings.TrimSpace(c.STRMExistMode) == "" {
		c.STRMExistMode = def.STRMExistMode
	}
	if strings.TrimSpace(c.TMDBAPIDomain) == "" {
		c.TMDBAPIDomain = def.TMDBAPIDomain
	}
	if strings.TrimSpace(c.TMDBImageDomain) == "" {
		c.TMDBImageDomain = def.TMDBImageDomain
	}
	if strings.TrimSpace(c.TMDBLanguage) == "" {
		c.TMDBLanguage = def.TMDBLanguage
	}
	if strings.TrimSpace(c.EmbyPathStyle) == "" {
		c.EmbyPathStyle = def.EmbyPathStyle
	}
	if strings.TrimSpace(c.EmbyWebhookToken) == "" {
		c.EmbyWebhookToken = def.EmbyWebhookToken
	}

	now := time.Now()
	_, err := s.db.Exec(`UPDATE core_config SET cookie_file_path=?,cookie_device_type=?,enable_openapi=?,openapi_app_id=?,api_interval_sec=?,account_info_text=?,strm_base_url=?,strm_format=?,strm_keep_ext=?,strm_exist_mode=?,tmdb_api_domain=?,tmdb_image_domain=?,tmdb_api_key=?,tmdb_language=?,http_proxy=?,emby_path_rules=?,emby_path_style=?,emby_refresh_on=?,emby_webhook_token=?,emby_notify_on=?,emby_sync_delete=?,updated_at=? WHERE id=1`,
		strings.TrimSpace(c.CookieFilePath), strings.TrimSpace(c.CookieDeviceType), boolToInt(c.EnableOpenAPI), strings.TrimSpace(c.OpenAPIAppID), c.APIIntervalSec, c.AccountInfoText,
		strings.TrimRight(strings.TrimSpace(c.STRMBaseURL), "/"), c.STRMFormat, boolToInt(c.STRMKeepExt), c.STRMExistMode,
		strings.TrimRight(strings.TrimSpace(c.TMDBAPIDomain), "/"), strings.TrimRight(strings.TrimSpace(c.TMDBImageDomain), "/"), strings.TrimSpace(c.TMDBAPIKey), c.TMDBLanguage,
		strings.TrimSpace(c.HTTPProxy), c.EmbyPathRules, c.EmbyPathStyle, boolToInt(c.EmbyRefreshOn),
		strings.TrimSpace(c.EmbyWebhookToken), boolToInt(c.EmbyNotifyOn), boolToInt(c.EmbySyncDelete), now)
	return err
}

func (s *Store) UpdateCoreAccountInfo(infoText string) error {
	_, err := s.db.Exec(`UPDATE core_config SET account_info_text=?,updated_at=? WHERE id=1`, infoText, time.Now())
	return err
}
