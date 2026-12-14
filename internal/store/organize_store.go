package store

import (
	"database/sql"
	"strings"
	"time"

	"skystrm/internal/model"
)

const DefaultCategoryYAML = `movie:
  动画电影:
    cid: ""
    genre_ids: "16"
  华语电影:
    cid: ""
    original_language: "zh, cn, bo, za"
  外语电影:
    cid: ""
tv:
  儿童:
    cid: ""
    genre_ids: "10762"
  国漫:
    cid: ""
    genre_ids: "16"
    origin_country: "CN, TW, HK"
  日番:
    cid: ""
    genre_ids: "16"
    origin_country: "JP"
  国产剧:
    cid: ""
    origin_country: "CN, TW, HK"
  欧美剧:
    cid: ""
    origin_country: "US, FR, GB, DE, ES, IT, NL, PT, RU, UK"
  日韩剧:
    cid: ""
    origin_country: "JP, KP, KR, TH, IN, SG"
  其他:
    cid: ""
`

const DefaultWashYAML = `电影洗版策略:
  mode: replace
  media_type: movie
  priority_level:
    - resource_pix: "2160p"
      resource_type: "Remux"
      resource_effect: "DV"
    - resource_pix: "4k"
      resource_type: "Remux"
      resource_effect: "DV"
    - resource_pix: "2160p"
      resource_type: "Remux"
      resource_effect: "HDR10+"
    - resource_pix: "2160p"
      resource_type: "Remux"
      resource_effect: "HDR10"
    - resource_pix: "1080p"
      resource_type: "Remux"
      resource_effect: "DV"
    - resource_pix: "1080p"
      resource_type: "Remux"
    - resource_pix: "2160p"
      resource_type: "BluRay"
      resource_effect: "DV"
    - resource_pix: "2160p"
      resource_type: "BluRay"
      resource_effect: "HDR10"
    - resource_pix: "1080p"
      resource_type: "BluRay"
    - resource_pix: "2160p"
      resource_type: "WEB-DL"
      resource_effect: "DV"
    - resource_pix: "2160p"
      resource_type: "WEB-DL"
    - resource_pix: "1080p"
      resource_type: "WEB-DL"
    - resource_pix: "2160p"
      resource_type: "ISO"
    - resource_pix: "1080p"
      resource_type: "ISO"

剧集洗版策略:
  mode: replace
  media_type: tv
  priority_level:
    - resource_pix: "2160p"
      resource_type: "Remux"
      resource_effect: "DV"
    - resource_pix: "2160p"
      resource_type: "BluRay"
    - resource_pix: "2160p"
      resource_type: "WEB-DL"
    - resource_pix: "1080p"
      resource_type: "BluRay"
    - resource_pix: "1080p"
      resource_type: "WEB-DL"
`

func DefaultOrganizeConfig() *model.OrganizeConfig {
	return &model.OrganizeConfig{
		ID:              1,
		AccountID:       1,
		Language:        "zh-CN",
		MinVideoMB:      0,
		GPTMode:         "disabled",
		MovieDirRule:    "{first_letter}-{title}<-{year}><-[tmdb={tmdb_id}]>",
		MovieFileRule:   "{title}<.{year}><.{resource_pix}><.{fps}><.{resource_version}><.{resource_source}><.{resource_type}><.{resource_effect}><.{video_encode}><.{audio_encode}><-{resource_team}>",
		TVDirRule:       "{first_letter}-{title}<-{year}><-[tmdb={tmdb_id}]>",
		SeasonDirRule:   "Season {season_num:02d}",
		EpisodeFileRule: "{title}<.{year}>.{season_episode}<.{resource_pix}><.{fps}><.{resource_version}><.{resource_source}><.{resource_type}><.{resource_effect}><.{video_encode}><.{audio_encode}><-{resource_team}>",
		CategoryYAML:    DefaultCategoryYAML,
		WashYAML:        DefaultWashYAML,
		LastRunStatus:   "idle",
	}
}

func (s *Store) GetOrganizeConfig() (*model.OrganizeConfig, error) {
	var c model.OrganizeConfig
	var pubUpd, lastRun sql.NullTime
	var cleanEmpty int
	err := s.db.QueryRow(`SELECT id,account_id,source_cid,source_path,exist_cid,exist_path,redundant_cid,redundant_path,skip_metadata_files,auto_scan_interval_min,clean_empty_dirs,tmdb_api_key,language,min_video_mb,blacklist,custom_words,public_words,public_words_url,public_words_updated,custom_regex,extra_teams,gpt_mode,openai_base_url,openai_model,openai_api_key,movie_dir_rule,movie_file_rule,tv_dir_rule,season_dir_rule,episode_file_rule,category_yaml,wash_yaml,last_run_at,last_run_status,last_run_summary,updated_at FROM organize_config WHERE id=1`).
		Scan(&c.ID, &c.AccountID, &c.SourceCID, &c.SourcePath, &c.ExistCID, &c.ExistPath, &c.RedundantCID, &c.RedundantPath, &c.SkipMetadataFiles, &c.AutoScanIntervalMin, &cleanEmpty, &c.TMDBAPIKey, &c.Language, &c.MinVideoMB, &c.Blacklist, &c.CustomWords, &c.PublicWords, &c.PublicWordsURL, &pubUpd, &c.CustomRegex, &c.ExtraTeams, &c.GPTMode, &c.OpenAIBaseURL, &c.OpenAIModel, &c.OpenAIAPIKey, &c.MovieDirRule, &c.MovieFileRule, &c.TVDirRule, &c.SeasonDirRule, &c.EpisodeFileRule, &c.CategoryYAML, &c.WashYAML, &lastRun, &c.LastRunStatus, &c.LastRunSummary, &c.UpdatedAt)
	if err != nil {
		return nil, err
	}
	c.CleanEmptyDirs = cleanEmpty == 1
	if pubUpd.Valid {
		t := pubUpd.Time
		c.PublicWordsUpdated = &t
	}
	if lastRun.Valid {
		t := lastRun.Time
		c.LastRunAt = &t
	}
	if strings.TrimSpace(c.CategoryYAML) == "" {
		c.CategoryYAML = DefaultCategoryYAML
	}
	if strings.TrimSpace(c.WashYAML) == "" {
		c.WashYAML = DefaultWashYAML
	}
	for _, line := range strings.Split(strings.ReplaceAll(c.PublicWords, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if t != "" && !strings.HasPrefix(t, "#") && !strings.HasPrefix(t, "//") {
			c.PublicWordsCount++
		}
	}
	return &c, nil
}

func (s *Store) SaveOrganizeConfig(c *model.OrganizeConfig) error {
	def := DefaultOrganizeConfig()
	if c.Language == "" {
		c.Language = def.Language
	}
	if c.GPTMode == "" {
		c.GPTMode = "disabled"
	}
	if c.MovieDirRule == "" {
		c.MovieDirRule = def.MovieDirRule
	}
	if c.MovieFileRule == "" {
		c.MovieFileRule = def.MovieFileRule
	}
	if c.TVDirRule == "" {
		c.TVDirRule = def.TVDirRule
	}
	if c.SeasonDirRule == "" {
		c.SeasonDirRule = def.SeasonDirRule
	}
	if c.EpisodeFileRule == "" {
		c.EpisodeFileRule = def.EpisodeFileRule
	}
	if strings.TrimSpace(c.CategoryYAML) == "" {
		c.CategoryYAML = DefaultCategoryYAML
	}
	if strings.TrimSpace(c.WashYAML) == "" {
		c.WashYAML = DefaultWashYAML
	}
	if c.AutoScanIntervalMin < 0 {
		c.AutoScanIntervalMin = 0
	}
	now := time.Now()
	_, err := s.db.Exec(`UPDATE organize_config SET account_id=?,source_cid=?,source_path=?,exist_cid=?,exist_path=?,redundant_cid=?,redundant_path=?,auto_scan_interval_min=?,clean_empty_dirs=?,tmdb_api_key=?,language=?,min_video_mb=?,blacklist=?,custom_words=?,public_words_url=?,custom_regex=?,extra_teams=?,gpt_mode=?,openai_base_url=?,openai_model=?,openai_api_key=?,movie_dir_rule=?,movie_file_rule=?,tv_dir_rule=?,season_dir_rule=?,episode_file_rule=?,category_yaml=?,wash_yaml=?,updated_at=? WHERE id=1`,
		c.AccountID, strings.TrimSpace(c.SourceCID), strings.TrimSpace(c.SourcePath), strings.TrimSpace(c.ExistCID), strings.TrimSpace(c.ExistPath), strings.TrimSpace(c.RedundantCID), strings.TrimSpace(c.RedundantPath), c.AutoScanIntervalMin, boolToInt(c.CleanEmptyDirs), strings.TrimSpace(c.TMDBAPIKey), c.Language, c.MinVideoMB, c.Blacklist, c.CustomWords, strings.TrimSpace(c.PublicWordsURL), c.CustomRegex, c.ExtraTeams, c.GPTMode, strings.TrimSpace(c.OpenAIBaseURL), strings.TrimSpace(c.OpenAIModel), strings.TrimSpace(c.OpenAIAPIKey), c.MovieDirRule, c.MovieFileRule, c.TVDirRule, c.SeasonDirRule, c.EpisodeFileRule, c.CategoryYAML, c.WashYAML, now)
	return err
}

func (s *Store) UpdateOrganizeRunState(status, summary string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE organize_config SET last_run_at=?,last_run_status=?,last_run_summary=?,updated_at=? WHERE id=1`, now, status, summary, now)
	return err
}

func (s *Store) SetOrganizeSkipMetadataFiles(skip bool) error {
	_, err := s.db.Exec(`UPDATE organize_config SET skip_metadata_files=?,updated_at=? WHERE id=1`, skip, time.Now())
	return err
}

func (s *Store) SavePublicWords(rawURL, content string) error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE organize_config SET public_words_url=?,public_words=?,public_words_updated=?,updated_at=? WHERE id=1`,
		strings.TrimSpace(rawURL), content, now, now)
	return err
}

func (s *Store) UpdatePublicWordsTimestamp() error {
	now := time.Now()
	_, err := s.db.Exec(`UPDATE organize_config SET public_words_updated=?,updated_at=? WHERE id=1`, now, now)
	return err
}

// --- Organize Cache (TMDB信息缓存) ---

const orgCacheCols = `id,cache_key,media_type,tmdb_id,title,en_title,year,genre_ids,origin_country,original_language,source,enabled,updated_at`

func scanOrgCache(sc scanner) (*model.OrganizeCache, error) {
	var c model.OrganizeCache
	var en int
	if err := sc.Scan(&c.ID, &c.CacheKey, &c.MediaType, &c.TMDBID, &c.Title, &c.EnTitle, &c.Year, &c.GenreIDs, &c.OriginCountry, &c.OriginalLanguage, &c.Source, &en, &c.UpdatedAt); err != nil {
		return nil, err
	}
	c.Enabled = en == 1
	return &c, nil
}

func (s *Store) GetOrganizeCache(key string) (*model.OrganizeCache, error) {
	row := s.db.QueryRow(`SELECT `+orgCacheCols+` FROM organize_cache WHERE cache_key=? AND enabled=1 LIMIT 1`, key)
	return scanOrgCache(row)
}

func (s *Store) FindEnabledOrganizeCache(mediaType string, tmdbID int, title string) (*model.OrganizeCache, error) {
	if tmdbID > 0 {
		row := s.db.QueryRow(`SELECT `+orgCacheCols+` FROM organize_cache WHERE enabled=1 AND tmdb_id=? AND (?='' OR media_type=?) ORDER BY id DESC LIMIT 1`, tmdbID, mediaType, mediaType)
		if c, err := scanOrgCache(row); err == nil {
			return c, nil
		}
	}
	if strings.TrimSpace(title) != "" {
		row := s.db.QueryRow(`SELECT `+orgCacheCols+` FROM organize_cache WHERE enabled=1 AND (?='' OR media_type=?) AND (LOWER(title)=LOWER(?) OR LOWER(en_title)=LOWER(?)) ORDER BY id DESC LIMIT 1`, mediaType, mediaType, strings.TrimSpace(title), strings.TrimSpace(title))
		if c, err := scanOrgCache(row); err == nil {
			return c, nil
		}
	}
	return nil, sql.ErrNoRows
}

func (s *Store) SaveOrganizeCache(c *model.OrganizeCache) error {
	if c.MediaType != "tv" {
		c.MediaType = "movie"
	}
	if strings.TrimSpace(c.Source) == "" {
		c.Source = "custom"
	}
	if strings.TrimSpace(c.CacheKey) == "" {
		if c.TMDBID > 0 {
			c.CacheKey = strings.ToLower(c.MediaType) + ":tmdb:" + strings.TrimSpace(strconvItoa(c.TMDBID))
		} else {
			c.CacheKey = strings.ToLower(c.MediaType + "|" + strings.TrimSpace(c.Title) + "|" + strings.TrimSpace(c.Year))
		}
	}
	now := time.Now()
	if c.ID > 0 {
		_, err := s.db.Exec(`UPDATE organize_cache SET cache_key=?,media_type=?,tmdb_id=?,title=?,en_title=?,year=?,genre_ids=?,origin_country=?,original_language=?,source=?,enabled=?,updated_at=? WHERE id=?`,
			strings.TrimSpace(c.CacheKey), c.MediaType, c.TMDBID, strings.TrimSpace(c.Title), strings.TrimSpace(c.EnTitle), strings.TrimSpace(c.Year), strings.TrimSpace(c.GenreIDs), strings.TrimSpace(c.OriginCountry), strings.TrimSpace(c.OriginalLanguage), c.Source, boolToInt(c.Enabled), now, c.ID)
		c.UpdatedAt = now
		return err
	}
	res, err := s.db.Exec(`
INSERT INTO organize_cache (cache_key,media_type,tmdb_id,title,en_title,year,genre_ids,origin_country,original_language,source,enabled,updated_at)
VALUES (?,?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(cache_key) DO UPDATE SET
	media_type=excluded.media_type,
	tmdb_id=excluded.tmdb_id,
	title=excluded.title,
	en_title=excluded.en_title,
	year=excluded.year,
	genre_ids=excluded.genre_ids,
	origin_country=excluded.origin_country,
	original_language=excluded.original_language,
	source=excluded.source,
	enabled=excluded.enabled,
	updated_at=excluded.updated_at`,
		strings.TrimSpace(c.CacheKey), c.MediaType, c.TMDBID, strings.TrimSpace(c.Title), strings.TrimSpace(c.EnTitle), strings.TrimSpace(c.Year), strings.TrimSpace(c.GenreIDs), strings.TrimSpace(c.OriginCountry), strings.TrimSpace(c.OriginalLanguage), c.Source, boolToInt(c.Enabled), now)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	c.UpdatedAt = now
	return nil
}

func (s *Store) UpsertOrganizeCache(c *model.OrganizeCache) error {
	c.Enabled = true
	return s.SaveOrganizeCache(c)
}

func (s *Store) QueryOrganizeCache(q model.OrganizeCacheQuery) (*model.OrganizeCachePage, error) {
	if q.Page <= 0 {
		q.Page = 1
	}
	if q.PageSize <= 0 {
		q.PageSize = 10
	}
	if q.PageSize > 200 {
		q.PageSize = 200
	}
	var conds []string
	var args []any
	if mt := strings.TrimSpace(q.MediaType); mt == "movie" || mt == "tv" {
		conds = append(conds, "media_type = ?")
		args = append(args, mt)
	}
	if st := strings.TrimSpace(q.Status); st == "enabled" {
		conds = append(conds, "enabled = 1")
	} else if st == "disabled" {
		conds = append(conds, "enabled = 0")
	}
	if tid := strings.TrimSpace(q.TMDBID); tid != "" {
		conds = append(conds, "CAST(tmdb_id AS TEXT) = ?")
		args = append(args, tid)
	}
	if kw := strings.TrimSpace(q.Keyword); kw != "" {
		like := "%" + kw + "%"
		conds = append(conds, "(title LIKE ? OR en_title LIKE ? OR cache_key LIKE ?)")
		args = append(args, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}

	var total int64
	if err := s.db.QueryRow("SELECT COUNT(*) FROM organize_cache"+where, args...).Scan(&total); err != nil {
		return nil, err
	}
	offset := (q.Page - 1) * q.PageSize
	qArgs := append(append([]any{}, args...), q.PageSize, offset)
	rows, err := s.db.Query("SELECT "+orgCacheCols+" FROM organize_cache"+where+" ORDER BY id DESC LIMIT ? OFFSET ?", qArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]model.OrganizeCache, 0)
	for rows.Next() {
		c, err := scanOrgCache(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, *c)
	}
	return &model.OrganizeCachePage{Items: items, Total: total, Page: q.Page, PageSize: q.PageSize}, rows.Err()
}

func (s *Store) SetOrganizeCacheEnabled(id int64, enabled bool) error {
	_, err := s.db.Exec(`UPDATE organize_cache SET enabled=?,updated_at=? WHERE id=?`, boolToInt(enabled), time.Now(), id)
	return err
}

func (s *Store) BatchDeleteOrganizeCache(ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	placeholders := make([]string, len(ids))
	args := make([]any, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = id
	}
	_, err := s.db.Exec("DELETE FROM organize_cache WHERE id IN ("+strings.Join(placeholders, ",")+")", args...)
	return err
}

func (s *Store) DeleteOrganizeCache(id int64) error {
	_, err := s.db.Exec(`DELETE FROM organize_cache WHERE id=?`, id)
	return err
}

func (s *Store) ClearOrganizeCache() error {
	_, err := s.db.Exec(`DELETE FROM organize_cache`)
	return err
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
