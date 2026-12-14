package organizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
)

type GPTRecognition struct {
	Title     string `json:"title"`
	EnTitle   string `json:"en_title"`
	Year      string `json:"year"`
	MediaType string `json:"media_type"` // "movie" | "tv"
	Season    int    `json:"season"`
	Episode   int    `json:"episode"`
}

func (s *Service) recognizeWithGPT(ctx context.Context, baseURL, modelName, apiKey, fileName string) (*GPTRecognition, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" || modelName == "" {
		return nil, errors.New("openai 地址或模型未配置")
	}
	endpoint := baseURL + "/chat/completions"
	if strings.HasSuffix(baseURL, "/chat/completions") {
		endpoint = baseURL
	}

	prompt := fmt.Sprintf(`你是一个影视文件名识别助手。请从下面的文件名中提取标准影视信息，只返回严格 JSON（不要 markdown 代码块或额外解释）：
{"title":"中文或主标题","en_title":"英文标题(若无则留空)","year":"4位年份(若无则留空)","media_type":"movie或tv","season":季号整数,"episode":集号整数}
文件名: %s`, fileName)

	bodyMap := map[string]any{
		"model":       modelName,
		"temperature": 0.1,
		"messages": []map[string]string{
			{"role": "system", "content": "Return strict JSON only."},
			{"role": "user", "content": prompt},
		},
	}
	payload, _ := json.Marshal(bodyMap)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := s.httpCli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("GPT 接口返回 HTTP %d", resp.StatusCode)
	}

	var res struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return nil, err
	}
	if len(res.Choices) == 0 {
		return nil, errors.New("GPT 返回为空")
	}
	raw := strings.TrimSpace(res.Choices[0].Message.Content)
	if start := strings.Index(raw, "{"); start >= 0 {
		if end := strings.LastIndex(raw, "}"); end > start {
			raw = raw[start : end+1]
		}
	}
	var out GPTRecognition
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, fmt.Errorf("解析 GPT JSON 失败: %w", err)
	}
	if out.MediaType != "tv" {
		out.MediaType = "movie"
	}
	return &out, nil
}
