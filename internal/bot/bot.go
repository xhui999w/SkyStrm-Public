package bot

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"skystrm/internal/driver/p115"
	"skystrm/internal/logger"
	"skystrm/internal/model"
	"skystrm/internal/store"
	syncengine "skystrm/internal/sync"
)

type DriverGetter interface {
	Get(accountID int64) (p115.Driver, error)
}

type Service struct {
	store   *store.Store
	drivers DriverGetter
	syncEng *syncengine.Engine
	log     *logger.Hub

	mu     sync.Mutex
	cancel context.CancelFunc
}

func NewService(st *store.Store, drivers DriverGetter, syncEng *syncengine.Engine, log *logger.Hub) *Service {
	return &Service{
		store:   st,
		drivers: drivers,
		syncEng: syncEng,
		log:     log,
	}
}

func (s *Service) Start(parentCtx context.Context) {
	s.Stop()
	cfg, err := s.store.GetBotConfig()
	if err != nil || !cfg.TGEnabled || cfg.TGBotToken == "" {
		return
	}
	ctx, cancel := context.WithCancel(parentCtx)
	s.mu.Lock()
	s.cancel = cancel
	s.mu.Unlock()

	s.log.Info("bot", "Telegram Bot 轮询已启动")
	go s.runTelegramLoop(ctx, cfg)
}

func (s *Service) Stop() {
	s.mu.Lock()
	cancel := s.cancel
	s.cancel = nil
	s.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (s *Service) tgHTTPClient(cfg *model.BotConfig) *http.Client {
	tr := &http.Transport{}
	proxyStr := strings.TrimSpace(cfg.TGProxyURL)
	if proxyStr == "" {
		if coreCfg, err := s.store.GetCoreConfig(); err == nil && strings.TrimSpace(coreCfg.HTTPProxy) != "" {
			proxyStr = strings.TrimSpace(coreCfg.HTTPProxy)
		}
	}
	if proxyStr != "" {
		if pu, err := url.Parse(proxyStr); err == nil {
			tr.Proxy = http.ProxyURL(pu)
		}
	}
	return &http.Client{Transport: tr, Timeout: 35 * time.Second}
}

// SendTestTelegram sends a test message to all configured TG user IDs.
func (s *Service) SendTestTelegram(ctx context.Context, cfg *model.BotConfig, text string) error {
	if strings.TrimSpace(cfg.TGBotToken) == "" {
		return fmt.Errorf("请先填写 TG 机器人 Token")
	}
	users := parseAllowedList(cfg.TGAllowedUsers)
	if len(users) == 0 {
		return fmt.Errorf("请先填写用户 ID")
	}
	cli := s.tgHTTPClient(cfg)
	for _, uidStr := range users {
		chatID, err := strconv.ParseInt(uidStr, 10, 64)
		if err != nil {
			return fmt.Errorf("无效的用户 ID: %s", uidStr)
		}
		if err := s.sendTelegramChecked(ctx, cli, cfg.TGBotToken, chatID, text); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) sendTelegramChecked(ctx context.Context, cli *http.Client, token string, chatID int64, text string) error {
	payload, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": text})
	u := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("连接 Telegram API 失败: %w", err)
	}
	defer resp.Body.Close()
	var res struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&res)
	if !res.OK {
		return fmt.Errorf("Telegram 发送失败: %s (HTTP %d)", res.Description, resp.StatusCode)
	}
	return nil
}

// SendTestWeCom sends an active Enterprise WeChat application message via configured API proxy.
func (s *Service) SendTestWeCom(ctx context.Context, cfg *model.BotConfig, text string) error {
	if strings.TrimSpace(cfg.WeComCorpID) == "" || strings.TrimSpace(cfg.WeComSecret) == "" || strings.TrimSpace(cfg.WeComAgentID) == "" {
		return fmt.Errorf("请先填写企业ID、应用Secret和应用ID")
	}
	agentID, err := strconv.Atoi(strings.TrimSpace(cfg.WeComAgentID))
	if err != nil {
		return fmt.Errorf("应用ID 必须为数字")
	}
	apiBase := strings.TrimRight(strings.TrimSpace(cfg.WeComAPIProxy), "/")
	if apiBase == "" {
		apiBase = "https://qyapi.weixin.qq.com"
	}
	cli := &http.Client{Timeout: 12 * time.Second}

	tokURL := fmt.Sprintf("%s/cgi-bin/gettoken?corpid=%s&corpsecret=%s",
		apiBase, url.QueryEscape(cfg.WeComCorpID), url.QueryEscape(cfg.WeComSecret))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tokURL, nil)
	if err != nil {
		return err
	}
	resp, err := cli.Do(req)
	if err != nil {
		return fmt.Errorf("获取企业微信 Token 失败: %w", err)
	}
	var tokRes struct {
		ErrCode     int    `json:"errcode"`
		ErrMsg      string `json:"errmsg"`
		AccessToken string `json:"access_token"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&tokRes)
	_ = resp.Body.Close()
	if tokRes.ErrCode != 0 || tokRes.AccessToken == "" {
		return fmt.Errorf("企业微信认证失败 (%d): %s", tokRes.ErrCode, tokRes.ErrMsg)
	}

	sendURL := fmt.Sprintf("%s/cgi-bin/message/send?access_token=%s", apiBase, url.QueryEscape(tokRes.AccessToken))
	body, _ := json.Marshal(map[string]any{
		"touser":  "@all",
		"msgtype": "text",
		"agentid": agentID,
		"text":    map[string]string{"content": text},
	})
	sreq, _ := http.NewRequestWithContext(ctx, http.MethodPost, sendURL, bytes.NewReader(body))
	sreq.Header.Set("Content-Type", "application/json")
	sresp, err := cli.Do(sreq)
	if err != nil {
		return fmt.Errorf("发送企业微信消息失败: %w", err)
	}
	defer sresp.Body.Close()
	var sres struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	_ = json.NewDecoder(sresp.Body).Decode(&sres)
	if sres.ErrCode != 0 {
		return fmt.Errorf("企业微信发送失败 (%d): %s", sres.ErrCode, sres.ErrMsg)
	}
	return nil
}

// NotifyAll pushes a notification asynchronously to all enabled messaging channels (WeCom & Telegram).
func (s *Service) NotifyAll(text string) {
	cfg, err := s.store.GetBotConfig()
	if err != nil {
		return
	}
	if cfg.TGEnabled && cfg.TGBotToken != "" && cfg.TGAllowedUsers != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := s.SendTestTelegram(ctx, cfg, text); err != nil {
				s.log.Warn("bot", "TG 通知推送失败: %v", err)
			}
		}()
	}
	if cfg.WeComEnabled && cfg.WeComCorpID != "" && cfg.WeComSecret != "" && cfg.WeComAgentID != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			if err := s.SendTestWeCom(ctx, cfg, text); err != nil {
				s.log.Warn("bot", "企业微信通知推送失败: %v", err)
			}
		}()
	}
}

func parseAllowedList(csv string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(csv, func(r rune) bool { return r == ',' || r == ' ' || r == '\n' }) {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func (s *Service) runTelegramLoop(ctx context.Context, cfg *model.BotConfig) {
	cli := s.tgHTTPClient(cfg)
	allowed := parseAllowedSet(cfg.TGAllowedUsers)
	offset := int64(0)

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}
		u := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?timeout=25&offset=%d", cfg.TGBotToken, offset)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			time.Sleep(3 * time.Second)
			continue
		}
		resp, err := cli.Do(req)
		if err != nil {
			time.Sleep(5 * time.Second)
			continue
		}
		var res struct {
			OK     bool `json:"ok"`
			Result []struct {
				UpdateID int64 `json:"update_id"`
				Message  *struct {
					Chat struct {
						ID int64 `json:"id"`
					} `json:"chat"`
					From struct {
						ID int64 `json:"id"`
					} `json:"from"`
					Text string `json:"text"`
				} `json:"message"`
			} `json:"result"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&res)
		_ = resp.Body.Close()

		for _, upd := range res.Result {
			if upd.UpdateID >= offset {
				offset = upd.UpdateID + 1
			}
			if upd.Message == nil || strings.TrimSpace(upd.Message.Text) == "" {
				continue
			}
			uid := strconv.FormatInt(upd.Message.From.ID, 10)
			if len(allowed) > 0 && !allowed[uid] {
				continue
			}
			reply := s.HandleCommand(ctx, cfg, upd.Message.Text)
			s.sendTelegram(ctx, cli, cfg.TGBotToken, upd.Message.Chat.ID, reply)
		}
	}
}

func (s *Service) sendTelegram(ctx context.Context, cli *http.Client, token string, chatID int64, text string) {
	payload, _ := json.Marshal(map[string]any{"chat_id": chatID, "text": text})
	u := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", token)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(payload))
	if err != nil {
		return
	}
	req.Header.Set("Content-Type", "application/json")
	if resp, err := cli.Do(req); err == nil {
		_ = resp.Body.Close()
	}
}

// HandleWeComCallback handles GET (verify) and POST (incoming encrypted XML message) from Enterprise WeChat.
func (s *Service) HandleWeComCallback(w http.ResponseWriter, r *http.Request) {
	cfg, err := s.store.GetBotConfig()
	if err != nil || !cfg.WeComEnabled {
		http.Error(w, "WeCom bot disabled", http.StatusServiceUnavailable)
		return
	}
	crypto, err := NewWeComCrypto(cfg.WeComToken, cfg.WeComEncodingAES, cfg.WeComCorpID)
	if err != nil {
		http.Error(w, "invalid WeCom crypto config: "+err.Error(), http.StatusInternalServerError)
		return
	}

	q := r.URL.Query()
	sig := q.Get("msg_signature")
	ts := q.Get("timestamp")
	nonce := q.Get("nonce")

	if r.Method == http.MethodGet {
		echostr := q.Get("echostr")
		if crypto.Signature(ts, nonce, echostr) != sig {
			http.Error(w, "invalid signature", http.StatusForbidden)
			return
		}
		plain, err := crypto.Decrypt(echostr)
		if err != nil {
			http.Error(w, "decrypt failed", http.StatusBadRequest)
			return
		}
		_, _ = w.Write(plain)
		return
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "read body failed", http.StatusBadRequest)
		return
	}
	var encXML struct {
		Encrypt string `xml:"Encrypt"`
	}
	if err := xml.Unmarshal(body, &encXML); err != nil {
		http.Error(w, "invalid xml", http.StatusBadRequest)
		return
	}
	if crypto.Signature(ts, nonce, encXML.Encrypt) != sig {
		http.Error(w, "invalid signature", http.StatusForbidden)
		return
	}
	plain, err := crypto.Decrypt(encXML.Encrypt)
	if err != nil {
		http.Error(w, "decrypt failed", http.StatusBadRequest)
		return
	}

	var msg struct {
		FromUserName string `xml:"FromUserName"`
		ToUserName   string `xml:"ToUserName"`
		Content      string `xml:"Content"`
	}
	if err := xml.Unmarshal(plain, &msg); err != nil {
		http.Error(w, "invalid inner xml", http.StatusBadRequest)
		return
	}

	replyText := s.HandleCommand(r.Context(), cfg, msg.Content)
	respInner := fmt.Sprintf(`<xml><ToUserName><![CDATA[%s]]></ToUserName><FromUserName><![CDATA[%s]]></FromUserName><CreateTime>%d</CreateTime><MsgType><![CDATA[text]]></MsgType><Content><![CDATA[%s]]></Content></xml>`,
		msg.FromUserName, msg.ToUserName, time.Now().Unix(), replyText)
	encResp, err := crypto.Encrypt([]byte(respInner))
	if err != nil {
		http.Error(w, "encrypt reply failed", http.StatusInternalServerError)
		return
	}
	respSig := crypto.Signature(ts, nonce, encResp)
	out := fmt.Sprintf(`<xml><Encrypt><![CDATA[%s]]></Encrypt><MsgSignature><![CDATA[%s]]></MsgSignature><TimeStamp>%s</TimeStamp><Nonce><![CDATA[%s]]></Nonce></xml>`,
		encResp, respSig, ts, nonce)
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(out))
}

func (s *Service) HandleCommand(ctx context.Context, cfg *model.BotConfig, raw string) string {
	text := strings.TrimSpace(raw)
	fields := strings.Fields(text)
	if len(fields) == 0 {
		return helpText()
	}
	cmd := strings.ToLower(fields[0])
	arg := strings.TrimSpace(strings.TrimPrefix(text, fields[0]))

	switch cmd {
	case "/start", "/help", "帮助":
		return helpText()
	case "/status", "状态":
		st, err := s.store.GetDashboardStats()
		if err != nil {
			return "获取状态失败: " + err.Error()
		}
		return fmt.Sprintf("SkyStrm 运行状态\n- 115 账号: %d\n- 同步任务: %d\n- 已索引文件: %d (STRM: %d)\n- 302 播放次数: %d\n- 已整理文件: %d",
			st.AccountCount, st.TaskCount, st.IndexedFiles, st.STRMFiles, st.Play302Count, st.OrganizedCnt)

	case "/sync", "同步":
		tasks, _ := s.store.ListSyncTasks()
		if len(tasks) == 0 {
			return "当前没有配置同步任务。"
		}
		targetID := tasks[0].ID
		if arg != "" {
			if id, err := strconv.ParseInt(arg, 10, 64); err == nil {
				targetID = id
			}
		}
		go func() {
			_, _ = s.syncEng.RunIncrementalSync(context.Background(), targetID)
		}()
		return fmt.Sprintf("已触发任务 #%d 的增量同步，请稍后查看日志。", targetID)

	case "/search", "搜片":
		if arg == "" {
			return "用法: /search 关键词"
		}
		items, err := s.store.SearchFileIndex(arg, 10)
		if err != nil {
			return "搜索失败: " + err.Error()
		}
		if len(items) == 0 {
			return fmt.Sprintf("本地索引未找到「%s」相关资源。", arg)
		}
		var sb strings.Builder
		sb.WriteString(fmt.Sprintf("找到 %d 条匹配资源:\n", len(items)))
		for i, it := range items {
			sb.WriteString(fmt.Sprintf("%d. %s\n", i+1, it.Name))
		}
		return sb.String()

	case "/save", "转存", "离线":
		if arg == "" {
			return "用法: /save <磁力链接/ed2k/http链接>"
		}
		if cfg.DefaultAccountID == 0 {
			return "未配置默认 115 账号，请在 Web 后台 Bot 设置中指定。"
		}
		drv, err := s.drivers.Get(cfg.DefaultAccountID)
		if err != nil {
			return "获取 115 客户端失败: " + err.Error()
		}
		if err := drv.AddOfflineTask(ctx, []string{arg}, cfg.DefaultSaveCID); err != nil {
			return "添加 115 离线任务失败: " + err.Error()
		}
		return "已成功提交到 115 离线下载队列！"

	default:
		return helpText()
	}
}

func helpText() string {
	return "SkyStrm Bot 指令:\n" +
		"/status - 查看系统状态\n" +
		"/sync [任务ID] - 触发增量同步\n" +
		"/search <关键词> - 搜索已索引影视\n" +
		"/save <链接> - 提交 115 离线下载"
}

func parseAllowedSet(csv string) map[string]bool {
	m := make(map[string]bool)
	for _, p := range strings.Split(csv, ",") {
		p = strings.TrimSpace(p)
		if p != "" {
			m[p] = true
		}
	}
	return m
}
