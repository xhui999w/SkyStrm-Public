package pt

import "strings"

// SitePreset describes a well-known Chinese PT site template for 1-click add & CookieCloud auto-discovery.
type SitePreset struct {
	Key            string   `json:"key"`
	Name           string   `json:"name"`
	Domain         string   `json:"domain"`
	Aliases        []string `json:"aliases,omitempty"`
	BaseURL        string   `json:"base_url"`
	SiteType       string   `json:"site_type"` // "nexusphp" | "mteam"
	CheckinPath    string   `json:"checkin_path"`
	SearchPath     string   `json:"search_path"`
	CheckinEnabled bool     `json:"checkin_enabled"`
	MinSeedHours   int      `json:"min_seed_hours"`
	Note           string   `json:"note"`
}

var BuiltinSitePresets = []SitePreset{
	{Key: "mteam", Name: "M-Team (馒头)", Domain: "kp.m-team.cc", Aliases: []string{"m-team.cc", "pt.m-team.cc", "api.m-team.cc", "next.m-team.cc", "test2.m-team.cc", "m-team.io", "zp.m-team.io"}, BaseURL: "https://kp.m-team.cc", SiteType: "mteam", CheckinPath: "", SearchPath: "/api/torrent/search", CheckinEnabled: false, MinSeedHours: 24, Note: "新版馒头需在编辑页填 x-api-key（免签到）"},
	{Key: "hhclub", Name: "憨憨 (HHClub)", Domain: "hhanclub.net", Aliases: []string{"hhanclub.top", "hhan.club"}, BaseURL: "https://hhanclub.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "支持 CookieCloud 自动导入与每日签到"},
	{Key: "audiences", Name: "观众 (Audiences)", Domain: "audiences.me", BaseURL: "https://audiences.me", SiteType: "nexusphp", CheckinPath: "", SearchPath: "/torrents.php", CheckinEnabled: false, MinSeedHours: 48, Note: "无常规签到页，支持搜索与 CookieCloud 同步"},
	{Key: "hdsky", Name: "天空 (HDSky)", Domain: "hdsky.me", BaseURL: "https://hdsky.me", SiteType: "nexusphp", CheckinPath: "/showup.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "大站，默认建议保种 48h+"},
	{Key: "chdbits", Name: "彩虹岛 (CHDBits)", Domain: "ptchdbits.co", Aliases: []string{"chdbits.co"}, BaseURL: "https://ptchdbits.co", SiteType: "nexusphp", CheckinPath: "", SearchPath: "/torrents.php", CheckinEnabled: false, MinSeedHours: 48, Note: "无常规签到页，支持 CookieCloud 同步"},
	{Key: "pterclub", Name: "猫站 (PTerClub)", Domain: "pterclub.net", Aliases: []string{"pterclub.com"}, BaseURL: "https://pterclub.net", SiteType: "nexusphp", CheckinPath: "/attendance-ajax.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "支持 AJAX 签到"},
	{Key: "ssd", Name: "春天 (SSD)", Domain: "springsunday.net", BaseURL: "https://springsunday.net", SiteType: "nexusphp", CheckinPath: "", SearchPath: "/torrents.php", CheckinEnabled: false, MinSeedHours: 48, Note: "无常规签到页，高清压制组大站"},
	{Key: "ourbits", Name: "示例站点A (OurBits)", Domain: "ourbits.club", BaseURL: "https://ourbits.club", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "支持每日签到"},
	{Key: "hdhome", Name: "家园 (HDHome)", Domain: "hdhome.org", BaseURL: "https://hdhome.org", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "支持每日签到"},
	{Key: "totheglory", Name: "听听歌 (TTG)", Domain: "totheglory.im", BaseURL: "https://totheglory.im", SiteType: "nexusphp", CheckinPath: "/signed.php", SearchPath: "/browse.php", CheckinEnabled: true, MinSeedHours: 48, Note: "老牌大站"},
	{Key: "keepfrds", Name: "朋友 (FRDS)", Domain: "pt.keepfrds.com", Aliases: []string{"keepfrds.com"}, BaseURL: "https://pt.keepfrds.com", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: false, MinSeedHours: 48, Note: "FRDS 压制组官方站"},
	{Key: "hddolby", Name: "高清杜比 (HDDolby)", Domain: "hddolby.com", BaseURL: "https://www.hddolby.com", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "杜比视界/HDR 站"},
	{Key: "zmpt", Name: "织梦 (ZMPT)", Domain: "zmpt.cc", BaseURL: "https://zmpt.cc", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "qingwa", Name: "青蛙 (QingWa)", Domain: "qingwapt.com", Aliases: []string{"new.qingwa.pro", "qingwa.pro"}, BaseURL: "https://www.qingwapt.com", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "redleaves", Name: "红叶 (RedLeaves)", Domain: "leaves.red", BaseURL: "https://leaves.red", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "ubits", Name: "UBits", Domain: "ubits.club", BaseURL: "https://ubits.club", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "piggo", Name: "猪猪 (PigGo)", Domain: "piggo.me", BaseURL: "https://piggo.me", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "haidan", Name: "海胆 (HaiDan)", Domain: "haidan.video", BaseURL: "https://www.haidan.video", SiteType: "nexusphp", CheckinPath: "/signin.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持 signin 签到"},
	{Key: "lemonhd", Name: "柠檬 (LemonHD)", Domain: "lemonhd.club", Aliases: []string{"lemonhd.org"}, BaseURL: "https://lemonhd.club", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "pttime", Name: "PT时间 (PTTime)", Domain: "pttime.org", BaseURL: "https://www.pttime.org", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "hdkylin", Name: "麒麟 (HDKylin)", Domain: "hdkyl.in", BaseURL: "https://www.hdkyl.in", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "rousi", Name: "肉丝 (Rousi)", Domain: "rousi.zip", BaseURL: "https://rousi.zip", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "crabpt", Name: "蟹黄堡 (CrabPT)", Domain: "crabpt.vip", BaseURL: "https://crabpt.vip", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "carpt", Name: "CARPT", Domain: "carpt.net", BaseURL: "https://carpt.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "soulvoice", Name: "聆音 (SoulVoice)", Domain: "pt.soulvoice.club", Aliases: []string{"soulvoice.club"}, BaseURL: "https://pt.soulvoice.club", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "ptcafe", Name: "咖啡 (PTCafe)", Domain: "ptcafe.club", BaseURL: "https://ptcafe.club", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "hdarea", Name: "高清视界 (HDArea)", Domain: "hdarea.club", Aliases: []string{"hdarea.co"}, BaseURL: "https://hdarea.club", SiteType: "nexusphp", CheckinPath: "/sign_in.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "nicept", Name: "老师 (NicePT)", Domain: "nicept.net", BaseURL: "https://www.nicept.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "1ptba", Name: "1PTBA", Domain: "1ptba.com", BaseURL: "https://1ptba.com", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "opencd", Name: "皇后 (OpenCD)", Domain: "open.cd", BaseURL: "https://open.cd", SiteType: "nexusphp", CheckinPath: "/plugin_sign-in.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "无损音乐大站"},
	{Key: "eastgame", Name: "吐鲁番 (TLF)", Domain: "pt.eastgame.org", Aliases: []string{"eastgame.org"}, BaseURL: "https://pt.eastgame.org", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "TLF 压制组站"},
	{Key: "pandapt", Name: "熊猫高清 (PandaPT)", Domain: "pandapt.net", BaseURL: "https://pandapt.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "tjupt", Name: "北洋园 (TJUPT)", Domain: "tjupt.org", BaseURL: "https://www.tjupt.org", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "高校大站"},
	{Key: "zhuque", Name: "朱雀 (ZhuQue)", Domain: "zhuque.in", BaseURL: "https://zhuque.in", SiteType: "custom", CheckinPath: "/api/gaming/firestone", SearchPath: "/torrents.php", CheckinEnabled: false, MinSeedHours: 24, Note: "支持 CookieCloud 同步"},
	{Key: "u2", Name: "幼儿园 (U2)", Domain: "u2.dmhy.org", BaseURL: "https://u2.dmhy.org", SiteType: "nexusphp", CheckinPath: "/showup.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 48, Note: "动漫原盘大站"},
	{Key: "hdfans", Name: "红豆饭 (HDFans)", Domain: "hdfans.org", BaseURL: "https://hdfans.org", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "discfan", Name: "蝶粉 (DiscFan)", Domain: "discfan.net", BaseURL: "https://discfan.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "cyanbug", Name: "大青虫 (CyanBug)", Domain: "cyanbug.net", BaseURL: "https://cyanbug.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "agsvpt", Name: "末日 (AGSVPT)", Domain: "agsvpt.com", BaseURL: "https://www.agsvpt.com", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "et8", Name: "他吹吹风 (TCCF)", Domain: "et8.org", BaseURL: "https://et8.org", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
	{Key: "pthome", Name: "铂金家 (PTHome)", Domain: "pthome.net", BaseURL: "https://pthome.net", SiteType: "nexusphp", CheckinPath: "/attendance.php", SearchPath: "/torrents.php", CheckinEnabled: true, MinSeedHours: 24, Note: "支持每日签到"},
}

// MatchPresetByDomain checks whether a CookieCloud domain matches any built-in PT site preset.
func MatchPresetByDomain(rawDomain string) (*SitePreset, bool) {
	dom := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(rawDomain), "."))
	dom = strings.TrimPrefix(dom, "www.")
	if dom == "" {
		return nil, false
	}
	for i := range BuiltinSitePresets {
		p := &BuiltinSitePresets[i]
		if domainMatches(dom, p.Domain) {
			return p, true
		}
		for _, alias := range p.Aliases {
			if domainMatches(dom, alias) {
				return p, true
			}
		}
	}
	return nil, false
}

func domainMatches(cookieDom, siteDom string) bool {
	cd := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(cookieDom), "."))
	cd = strings.TrimPrefix(cd, "www.")
	sd := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(siteDom), "."))
	sd = strings.TrimPrefix(sd, "www.")
	if cd == "" || sd == "" {
		return false
	}
	return cd == sd || strings.HasSuffix(cd, "."+sd) || strings.HasSuffix(sd, "."+cd)
}
