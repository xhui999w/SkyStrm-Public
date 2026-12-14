package organizer

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
)

// ReadTMDB uses the organizer's configured TMDB endpoint and proxy.
func (s *Service) ReadTMDB(ctx context.Context, endpoint string, params url.Values, target any) error {
	return s.readTMDB(ctx, "/3/"+endpoint, params, target)
}

func (s *Service) ReadTMDBList(ctx context.Context, id int, params url.Values, target any) error {
	return s.readTMDB(ctx, fmt.Sprintf("/4/list/%d", id), params, target)
}

var tmdbImagePath = regexp.MustCompile(`^/[A-Za-z0-9_-]{1,100}\.(jpg|jpeg|png|webp)$`)

func (s *Service) ReadTMDBPoster(ctx context.Context, path string) ([]byte, string, error) {
	if !tmdbImagePath.MatchString(path) {
		return nil, "", fmt.Errorf("invalid TMDB poster path")
	}
	client, _ := s.tmdbClientAndBase()
	noRedirect := *client
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://image.tmdb.org/t/p/w342"+path, nil)
	if err != nil {
		return nil, "", err
	}
	response, err := noRedirect.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("TMDB poster HTTP %d", response.StatusCode)
	}
	const maxPosterSize = 1 << 20
	contents, err := io.ReadAll(io.LimitReader(response.Body, maxPosterSize+1))
	if err != nil {
		return nil, "", err
	}
	contentType := http.DetectContentType(contents)
	if len(contents) > maxPosterSize || (contentType != "image/jpeg" && contentType != "image/png" && contentType != "image/webp") {
		return nil, "", fmt.Errorf("invalid TMDB poster response")
	}
	return contents, contentType, nil
}

func (s *Service) readTMDB(ctx context.Context, endpoint string, params url.Values, target any) error {
	core, err := s.store.GetCoreConfig()
	if err != nil {
		return err
	}
	cfg, err := s.store.GetOrganizeConfig()
	if err != nil {
		return err
	}
	key := core.TMDBAPIKey
	if key == "" {
		key = cfg.TMDBAPIKey
	}
	if key == "" {
		return fmt.Errorf("请先在核心配置中设置 TMDB API Key")
	}
	language := core.TMDBLanguage
	if language == "" {
		language = "zh-CN"
	}
	params.Set("language", language)
	client, base := s.tmdbClientAndBase()
	req, err := newTMDBGetRequest(ctx, base+endpoint+"?"+params.Encode(), key)
	if err != nil {
		return fmt.Errorf("TMDB 接口地址无效")
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("无法连接 TMDB，请检查代理和接口地址")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("TMDB 返回 HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(target); err != nil {
		return fmt.Errorf("TMDB 响应无法读取")
	}
	return nil
}
