(() => {
  const ICONS = {
    clapper: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M20.2 6 3 11l-.9-2.4c-.3-1.1.3-2.2 1.3-2.5l13.5-4c1.1-.3 2.2.3 2.5 1.3Z"/><path d="m6.2 5.3 3.1 3.9"/><path d="m12.4 3.4 3.1 4"/><path d="M3 11h18v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2Z"/></svg>',
    gear: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.65 1.65 0 0 0 .33 1.82l.06.06a2 2 0 1 1-2.83 2.83l-.06-.06a1.65 1.65 0 0 0-1.82-.33 1.65 1.65 0 0 0-1 1.51V21a2 2 0 0 1-4 0v-.09A1.65 1.65 0 0 0 9 19.4a1.65 1.65 0 0 0-1.82.33l-.06.06a2 2 0 1 1-2.83-2.83l.06-.06a1.65 1.65 0 0 0 .33-1.82 1.65 1.65 0 0 0-1.51-1H3a2 2 0 0 1 0-4h.09A1.65 1.65 0 0 0 4.6 9a1.65 1.65 0 0 0-.33-1.82l-.06-.06a2 2 0 1 1 2.83-2.83l.06.06a1.65 1.65 0 0 0 1.82.33H9a1.65 1.65 0 0 0 1-1.51V3a2 2 0 0 1 4 0v.09a1.65 1.65 0 0 0 1 1.51 1.65 1.65 0 0 0 1.82-.33l.06-.06a2 2 0 1 1 2.83 2.83l-.06.06a1.65 1.65 0 0 0-.33 1.82V9c.26.6.85 1 1.51 1H21a2 2 0 0 1 0 4h-.09a1.65 1.65 0 0 0-1.51 1Z"/></svg>',
    layers: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 2 7 12 12 22 7 12 2"/><polyline points="2 17 12 22 22 17"/><polyline points="2 12 12 17 22 12"/></svg>',
    search: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="11" cy="11" r="8"/><path d="m21 21-4.3-4.3"/></svg>',
    edit: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M17 3a2.85 2.83 0 1 1 4 4L7.5 20.5 2 22l1.5-5.5Z"/></svg>',
    copy: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="14" height="14" x="8" y="8" rx="2" ry="2"/><path d="M4 16c-1.1 0-2-.9-2-2V4c0-1.1.9-2 2-2h10c1.1 0 2 .9 2 2"/></svg>',
    trash: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M3 6h18"/><path d="M19 6v14c0 1-1 2-2 2H7c-1 0-2-1-2-2V6"/><path d="M8 6V4c0-1 1-2 2-2h4c1 0 2 1 2 2v2"/></svg>',
    grip: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="9" cy="5" r="1"/><circle cx="9" cy="12" r="1"/><circle cx="9" cy="19" r="1"/><circle cx="15" cy="5" r="1"/><circle cx="15" cy="12" r="1"/><circle cx="15" cy="19" r="1"/></svg>',
    flask: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M10 2v7.527a2 2 0 0 1-.211.896L4.72 20.55a1 1 0 0 0 .9 1.45h12.76a1 1 0 0 0 .9-1.45l-5.069-10.127A2 2 0 0 1 14 9.527V2"/><path d="M8.5 2h7"/><path d="M7 16h10"/></svg>',
    help: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="10"/><path d="M9.09 9a3 3 0 0 1 5.83 1c0 2-3 3-3 3"/><line x1="12" y1="17" x2="12.01" y2="17"/></svg>',
    upload: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><polyline points="17 8 12 3 7 8"/><line x1="12" y1="3" x2="12" y2="15"/></svg>',
    save: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2Z"/><polyline points="17 21 17 13 7 13 7 21"/><polyline points="7 3 7 8 15 8"/></svg>',
    monitor: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="20" height="14" x="2" y="3" rx="2"/><line x1="8" y1="21" x2="16" y2="21"/><line x1="12" y1="17" x2="12" y2="21"/></svg>',
    film: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="18" x="3" y="3" rx="2"/><path d="M7 3v18"/><path d="M17 3v18"/><path d="M3 7.5h4"/><path d="M3 12h18"/><path d="M3 16.5h4"/><path d="M17 7.5h4"/><path d="M17 16.5h4"/></svg>',
    code: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polyline points="16 18 22 12 16 6"/><polyline points="8 6 2 12 8 18"/></svg>',
    cc: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect width="18" height="14" x="3" y="5" rx="2"/><path d="M10 10a2 2 0 1 0 0 4"/><path d="M16 10a2 2 0 1 0 0 4"/></svg>',
    sun: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="4"/><path d="M12 2v2"/><path d="M12 20v2"/><path d="m4.93 4.93 1.41 1.41"/><path d="m17.66 17.66 1.41 1.41"/><path d="M2 12h2"/><path d="M20 12h2"/><path d="m6.34 17.66-1.41 1.41"/><path d="m19.07 4.93-1.41 1.41"/></svg>',
    wave: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M2 10v3"/><path d="M6 6v11"/><path d="M10 3v18"/><path d="M14 8v7"/><path d="M18 5v13"/><path d="M22 10v3"/></svg>',
    folder: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.93a2 2 0 0 1-1.66-.9l-.82-1.2A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13c0 1.1.9 2 2 2Z"/></svg>',
    star: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>',
    crown: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m2 4 3 12h14l3-12-6 7-4-7-4 7-6-7zm3 16h14"/></svg>',
    mic: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 2a3 3 0 0 0-3 3v7a3 3 0 0 0 6 0V5a3 3 0 0 0-3-3Z"/><path d="M19 10v2a7 7 0 0 1-14 0v-2"/><line x1="12" y1="19" x2="12" y2="22"/></svg>',
    box: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M21 16V8a2 2 0 0 0-1-1.73l-7-4a2 2 0 0 0-2 0l-7 4A2 2 0 0 0 3 8v8a2 2 0 0 0 1 1.73l7 4a2 2 0 0 0 2 0l7-4A2 2 0 0 0 21 16z"/><polyline points="3.27 6.96 12 12.01 20.73 6.96"/><line x1="12" y1="22.08" x2="12" y2="12"/></svg>',
    zap: '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><polygon points="13 2 3 14 12 14 11 22 21 10 12 10 13 2"/></svg>',
  };

  // Tri-state token categories matching mockup + SkyStrm backend
  const TOKEN_GROUPS = [
    {
      id: 'res',
      title: '分辨率',
      icon: 'monitor',
      items: [
        { key: '4K', label: '4K' },
        { key: '1080P', label: '1080P' },
        { key: '720P', label: '720P' },
      ],
    },
    {
      id: 'qual',
      title: '视频质量',
      icon: 'film',
      items: [
        { key: 'REMUX', label: 'REMUX' },
        { key: 'WEBDL', label: 'WEB-DL' },
        { key: 'BLURAY', label: 'BLURAY' },
        { key: 'UHD', label: 'UHD' },
        { key: 'BLU', label: '蓝光原盘' },
      ],
    },
    {
      id: 'codec',
      title: '视频编码',
      icon: 'code',
      items: [
        { key: 'H265', label: 'H265' },
        { key: 'H264', label: 'H264' },
      ],
    },
    {
      id: 'sub',
      title: '字幕与配音',
      icon: 'cc',
      items: [
        { key: 'SPECSUB', label: '特效字幕' },
        { key: 'CNSUB', label: '中文字幕' },
        { key: 'OFFICIAL', label: '官种' },
        { key: 'CNVO', label: '国语配音' },
        { key: 'HKVO', label: '粤语配音' },
      ],
    },
    {
      id: 'visual',
      title: '画面效果',
      icon: 'sun',
      items: [
        { key: 'DOLBY', label: '杜比视界' },
        { key: 'HDR', label: 'HDR' },
        { key: 'HDR10P', label: 'HDR10+' },
        { key: 'SDR', label: 'SDR' },
        { key: '3D', label: '3D' },
      ],
    },
    {
      id: 'audio',
      title: '音效',
      icon: 'wave',
      items: [
        { key: 'ATMOS', label: '杜比全景声' },
        { key: 'DTSX', label: 'DTS:X' },
        { key: 'TRUEHD', label: 'TrueHD' },
        { key: 'DTSHDMA', label: 'DTS-HD MA' },
      ],
    },
    {
      id: 'format',
      title: '文件格式',
      icon: 'folder',
      accent: true,
      badge: '含 ISO / BDMV · 建议用于排除',
      items: [
        { key: 'MKV', label: 'MKV' },
        { key: 'MP4', label: 'MP4' },
        { key: 'ISO', label: 'ISO' },
        { key: 'BDMV', label: 'BDMV' },
        { key: 'M2TS', label: 'M2TS' },
        { key: 'TS', label: 'TS' },
        { key: 'AVI', label: 'AVI' },
      ],
    },
    {
      id: 'other',
      title: '其他属性',
      icon: 'star',
      items: [
        { key: '60FPS', label: '60FPS' },
        { key: 'FREE', label: 'PT免费促销' },
      ],
    },
  ];

  const TOKEN_LABEL_MAP = {
    DV_HDR10: 'DV+HDR10 兼容',
    WEBRIP: 'WEBRip',
    HDTV: 'HDTV',
    ENGSUB: '英文字幕',
    NOSUB: '无字幕',
    ORIGINAL: '原声优先',
    PLAIN_AUDIO: '普通音效',
    LPCM: 'LPCM',
    DDP: 'DD+',
    DTS: 'DTS',
    AC3: 'AC3',
    AAC: 'AAC',
    CH71: '7.1',
    CH51: '5.1',
    CH20: '2.0',
    NATIVE_FPS: '原生帧率',
    '12BIT': '12bit',
    '10BIT': '10bit',
    '8BIT': '8bit',
    PROPER: 'PROPER / REPACK',
    NORMAL_VER: '普通版本',
  };
  TOKEN_GROUPS.forEach(g => g.items.forEach(it => { TOKEN_LABEL_MAP[it.key] = it.label; }));

  function buildDefaultDimensions(kind) {
    const isTV = kind === 'tv';
    return [
      { key: 'resolution', name: '分辨率', enabled: true, order: ['4K', '1080P', '720P'], excluded: [] },
      {
        key: 'source_quality',
        name: '视频质量',
        enabled: true,
        order: isTV
          ? ['WEBDL', 'REMUX', 'BLU', 'BLURAY', 'WEBRIP', 'HDTV']
          : ['REMUX', 'BLU', 'BLURAY', 'WEBDL', 'WEBRIP', 'HDTV'],
        excluded: [],
      },
      { key: 'subtitle', name: '字幕', enabled: true, order: ['SPECSUB', 'CNSUB', 'ENGSUB', 'NOSUB'], excluded: [] },
      { key: 'dubbing', name: '配音', enabled: true, order: ['ORIGINAL', 'HKVO', 'CNVO'], excluded: [] },
      { key: 'visual', name: '画面效果', enabled: true, order: ['DV_HDR10', 'DOLBY|HDR10P', 'HDR', 'SDR'], excluded: [] },
      { key: 'audio_object', name: '音效', enabled: true, order: ['ATMOS', 'DTSX', 'PLAIN_AUDIO'], excluded: [] },
      { key: 'audio_codec', name: '音质', enabled: true, order: ['TRUEHD|DTSHDMA|LPCM', 'DDP', 'DTS', 'AC3', 'AAC'], excluded: [] },
      { key: 'channels', name: '声道', enabled: true, order: ['CH71', 'CH51', 'CH20'], excluded: [] },
      { key: 'codec', name: '视频编码', enabled: true, order: ['H265', 'H264'], excluded: [] },
      { key: 'framerate', name: '帧率', enabled: true, order: isTV ? ['60FPS', 'NATIVE_FPS'] : ['NATIVE_FPS', '60FPS'], excluded: [] },
      { key: 'bitdepth', name: '色深', enabled: true, order: ['10BIT', '8BIT'], excluded: [] },
      { key: 'container', name: '封装格式', enabled: true, order: ['MKV', 'MP4', 'M2TS', 'ISO'], excluded: [] },
      { key: 'revision', name: '修正版本', enabled: true, order: ['PROPER', 'NORMAL_VER'], excluded: [] },
    ];
  }

  function flattenDimOrder(order) {
    const out = [];
    (order || []).forEach(grp => {
      const parts = String(grp || '').split('|').map(s => s.trim().toUpperCase()).filter(Boolean);
      parts.forEach((tok, idx) => {
        out.push({ tok, eqNext: idx < parts.length - 1 });
      });
    });
    if (out.length) out[out.length - 1].eqNext = false;
    return out;
  }

  function unflattenDimOrder(flat) {
    const groups = [];
    let cur = [];
    (flat || []).forEach((item, idx) => {
      cur.push(item.tok);
      if (!item.eqNext || idx === flat.length - 1) {
        groups.push(cur.join('|'));
        cur = [];
      }
    });
    return groups;
  }

  const SOURCE_LABELS = {
    '': '跟随全局策略',
    quality_first: '画质优先 · 同画质网盘优先',
    cloud_first: '网盘优先 · PT 兜底',
    pt_first: 'PT 优先 · 网盘兜底',
    cloud_only: '仅网盘来源',
    pt_only: '仅 PT 站点',
  };

  const MIN_RES_LABELS = {
    '': '不限',
    '2160p': '4K (2160P)',
    '1080p': '1080P',
    '720p': '720P',
  };

  const QUICK_EXCLUDE_PRESETS = ['H&R', 'ISO', 'BDMV', 'CAM', 'TC', '枪版', '预告', 'Sample', '3D', '720P', '国语配音', '粤语配音'];
  const QUICK_INCLUDE_PRESETS = ['中字', '特效字幕', '4K', 'H265', '杜比视界', '国语', '60FPS'];

  // 6 curated rule templates (Movie/TV dual defaults + Apple TV 4K Dolby quality tuned)
  const RULE_TEMPLATES = [
    {
      id: 'movie_quality',
      name: '电影质量优先',
      shortDesc: 'REMUX ＞ 蓝光原盘 ＞ BluRay ＞ WEB-DL',
      icon: 'crown',
      color: 'c-gold',
      rule: {
        name: '电影质量优先',
        description: '电影收藏优先（Apple TV 4K + 杜比适配）：13 维 ＞ 排序表，REMUX ＞ 蓝光原盘 ＞ BluRay ＞ WEB-DL，特效字幕 ＞ 普通中字',
        enabled: true,
        rule_mode: 'matrix',
        source_priority: 'cloud_first',
        include: '',
        exclude: 'H&R, CAM, TC, 枪版',
        min_resolution: '1080p',
        strict_tier_match: false,
        only_free: false,
        min_seeders: 0,
        dimension_ranks: buildDefaultDimensions('movie'),
        tier_items: [
          { name: '4K REMUX · 特效 · 杜比', enabled: true, tokens: ['4K', 'REMUX', 'SPECSUB', 'DOLBY', 'ATMOS'] },
          { name: '4K REMUX · 中字 · 杜比', enabled: true, tokens: ['4K', 'REMUX', 'CNSUB', 'DOLBY'] },
          { name: '4K REMUX · 杜比', enabled: true, tokens: ['4K', 'REMUX', 'DOLBY'] },
          { name: '4K REMUX · 基础', enabled: true, tokens: ['4K', 'REMUX'] },
          { name: '4K 蓝光原盘', enabled: true, tokens: ['4K', 'BLU'] },
          { name: '4K BluRay · 压制', enabled: true, tokens: ['4K', 'BLURAY', 'H265'] },
          { name: '4K WEB-DL · 杜比', enabled: true, tokens: ['4K', 'WEBDL', 'H265', 'DOLBY'] },
          { name: '4K · 基础', enabled: true, tokens: ['4K'] },
          { name: '1080P REMUX / 蓝光', enabled: true, tokens: ['1080P', 'BLURAY'] },
          { name: '1080P · 兜底', enabled: true, tokens: ['1080P'] },
        ],
      },
    },
    {
      id: 'tv_quality',
      name: '剧集追更优先',
      shortDesc: '4K WEB-DL · 60FPS · 杜比 · 及时补集',
      icon: 'star',
      color: 'c-blue',
      rule: {
        name: '剧集追更优先',
        description: '剧集/国漫追更优先：13 维 ＞ 排序表，WEB-DL / 原生 60FPS 优先补齐缺集，特效字幕 ＞ 普通中字',
        enabled: true,
        rule_mode: 'matrix',
        source_priority: 'cloud_first',
        include: '',
        exclude: 'H&R, CAM, TC, 枪版',
        min_resolution: '1080p',
        strict_tier_match: false,
        only_free: false,
        min_seeders: 0,
        dimension_ranks: buildDefaultDimensions('tv'),
        tier_items: [
          { name: '4K WEB-DL · 特效 · 60FPS', enabled: true, tokens: ['4K', 'WEBDL', 'H265', 'SPECSUB', '60FPS'] },
          { name: '4K WEB-DL · 特效 · 杜比', enabled: true, tokens: ['4K', 'WEBDL', 'H265', 'SPECSUB', 'DOLBY', 'ATMOS'] },
          { name: '4K WEB-DL · 杜比全景声', enabled: true, tokens: ['4K', 'WEBDL', 'H265', 'DOLBY', 'ATMOS'] },
          { name: '4K 高帧 60FPS', enabled: true, tokens: ['4K', 'H265', '60FPS'] },
          { name: '4K WEB-DL · H265', enabled: true, tokens: ['4K', 'WEBDL', 'H265'] },
          { name: '4K REMUX', enabled: true, tokens: ['4K', 'REMUX'] },
          { name: '4K · 基础', enabled: true, tokens: ['4K'] },
          { name: '1080P WEB-DL · 中字', enabled: true, tokens: ['1080P', 'WEBDL', 'CNSUB'] },
          { name: '1080P · H265', enabled: true, tokens: ['1080P', 'H265'] },
          { name: '1080P · 兜底', enabled: true, tokens: ['1080P'] },
        ],
      },
    },
    {
      id: 'zhsub',
      name: '中文字幕优先',
      shortDesc: '特效字幕 · 中文字幕 · 高清',
      icon: 'cc',
      color: 'c-indigo',
      rule: {
        name: '中文字幕优先',
        description: '外语电影/美剧/日剧推荐：优先特效字幕与内封中字，避免抓到无字幕生肉',
        enabled: true,
        source_priority: 'cloud_first',
        include: '',
        exclude: 'H&R, ISO, BDMV, CAM, 枪版',
        min_resolution: '1080p',
        strict_tier_match: false,
        tier_items: [
          { name: '4K · 特效字幕 · 杜比', enabled: true, tokens: ['4K', 'SPECSUB', 'DOLBY'] },
          { name: '4K · 特效字幕', enabled: true, tokens: ['4K', 'SPECSUB'] },
          { name: '4K · 中文字幕 · 杜比', enabled: true, tokens: ['4K', 'CNSUB', 'DOLBY'] },
          { name: '4K · 中文字幕', enabled: true, tokens: ['4K', 'CNSUB'] },
          { name: '1080P · 特效字幕', enabled: true, tokens: ['1080P', 'SPECSUB'] },
          { name: '1080P · 中文字幕', enabled: true, tokens: ['1080P', 'CNSUB'] },
        ],
      },
    },
    {
      id: 'cnvo',
      name: '国语配音优先',
      shortDesc: '国语配音 · 高清画质 · 家庭观影',
      icon: 'mic',
      color: 'c-teal',
      rule: {
        name: '国语配音优先',
        description: '动画/家庭观影/长辈追剧：优先国语配音版本，兼顾 4K / 1080P 画质',
        enabled: true,
        source_priority: 'cloud_first',
        include: '',
        exclude: 'H&R, ISO, BDMV, CAM, 枪版',
        min_resolution: '1080p',
        strict_tier_match: false,
        tier_items: [
          { name: '4K · 国配 · 杜比', enabled: true, tokens: ['4K', 'CNVO', 'DOLBY'] },
          { name: '4K · 国语配音', enabled: true, tokens: ['4K', 'CNVO'] },
          { name: '1080P · 国配 · H265', enabled: true, tokens: ['1080P', 'CNVO', 'H265'] },
          { name: '1080P · 国语配音', enabled: true, tokens: ['1080P', 'CNVO'] },
          { name: '1080P · 中字兜底', enabled: true, tokens: ['1080P', 'CNSUB'] },
        ],
      },
    },
    {
      id: 'compact',
      name: '容量优先',
      shortDesc: 'H265 · 1080P · 体积小省空间',
      icon: 'box',
      color: 'c-orange',
      rule: {
        name: '容量优先',
        description: '长篇剧集/综艺省空间方案：首选 H265 WEB-DL，排除原盘与 REMUX，PT 限制单种 ≤ 20GB',
        enabled: true,
        source_priority: 'cloud_first',
        include: '',
        exclude: 'H&R, ISO, BDMV, REMUX',
        min_resolution: '1080p',
        strict_tier_match: false,
        max_size_gb: 20,
        tier_items: [
          { name: '1080P · WEB-DL · H265 · 中字', enabled: true, tokens: ['1080P', 'WEBDL', 'H265', 'CNSUB', '!REMUX'] },
          { name: '1080P · WEB-DL · H265', enabled: true, tokens: ['1080P', 'WEBDL', 'H265', '!REMUX'] },
          { name: '4K · WEB-DL · H265', enabled: true, tokens: ['4K', 'WEBDL', 'H265', '!REMUX'] },
          { name: '1080P · H264 兜底', enabled: true, tokens: ['1080P', 'H264', '!REMUX'] },
        ],
      },
    },
    {
      id: 'speed',
      name: '更新速度优先',
      shortDesc: '尽快获取最新连载 / 60FPS',
      icon: 'zap',
      color: 'c-rose',
      rule: {
        name: '更新速度优先',
        description: '连载国漫/热播剧追更：第一时间抓取 4K 60FPS / WEB-DL 最新集数，不死等蓝光原盘',
        enabled: true,
        source_priority: 'cloud_first',
        include: '',
        exclude: 'H&R, ISO, BDMV, CAM, TC, 枪版, 预告',
        min_resolution: '1080p',
        strict_tier_match: false,
        tier_items: [
          { name: '4K · 60FPS · WEB-DL', enabled: true, tokens: ['4K', 'WEBDL', '60FPS'] },
          { name: '4K · WEB-DL · 杜比', enabled: true, tokens: ['4K', 'WEBDL', 'DOLBY'] },
          { name: '4K · WEB-DL', enabled: true, tokens: ['4K', 'WEBDL'] },
          { name: '1080P · 60FPS · WEB-DL', enabled: true, tokens: ['1080P', 'WEBDL', '60FPS'] },
          { name: '1080P · WEB-DL', enabled: true, tokens: ['1080P', 'WEBDL'] },
          { name: '1080P · 兜底', enabled: true, tokens: ['1080P'] },
        ],
      },
    },
  ];

  // Full 60-tier 多级规则 「质量优先」 preset for 1-click import
  const MP_WOBAO_FULL_TIERS = [];

  const DEFAULT_TEST_SAMPLES = [
    '凡人修仙传.S01E204.2026.2160p.WEB-DL.H265.60fps.特效字幕-ADWeb | 115',
    'Dune.Part.Two.2024.2160p.UHD.REMUX.HEVC.Dolby.Vision.TrueHD.Atmos.特效字幕-CHD | pt | Free | 48 | 68.5',
    'Dune.Part.Two.2024.2160p.BluRay.ISO.原盘-HDHome | pt | Free | 22 | 92.0',
    '凡人修仙传.S01E204.2026.2160p.WEB-DL.H265.DDP5.1-HHWEB | 115',
    'The.Last.of.Us.Episode.05.2160p.WEB-DL.DV.Atmos.H265.中字 | 115',
    '凡人修仙传.S01E204.1080p.WEB-DL.H265.中字 | 115',
    '凡人修仙传.S01E204.720p.WEB-DL.H264 | 115',
    'Dune.Part.Two.2024.2160p.REMUX.H&R-MTeam | pt | 50% | 15 | 65.0',
  ].join('\n');

  // --- State ---
  let settingsData = null;
  let activeRuleIdx = 0;
  let selectedTierIdx = 0;
  let tierSearchQuery = '';
  let globalEditExpanded = false;
  let openKwPicker = ''; // '' | 'include' | 'exclude'
  let dirty = false;
  let dragTierIdx = -1;
  let activeSubModal = ''; // '', 'test', 'help', 'import'
  let testTab = 'samples'; // 'samples' | 'live'
  let testSampleText = DEFAULT_TEST_SAMPLES;
  let testLiveKeyword = '凡人修仙传';
  let testLiveKind = 'tv';
  let testRunning = false;
  let testResult = null;
  let testError = '';

  function esc(v) {
    return String(v == null ? '' : v)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function clone(obj) {
    return JSON.parse(JSON.stringify(obj));
  }

  function normalizeToken(t) {
    const u = String(t || '').trim().toUpperCase();
    if (!u) return '';
    if (u.startsWith('NO_')) return '!' + u.slice(3);
    if (u === '2160P') return '4K';
    if (u === 'WEB-DL') return 'WEBDL';
    if (u === 'DV') return 'DOLBY';
    if (u === 'HEVC') return 'H265';
    if (u === 'AVC') return 'H264';
    if (u === 'ZHSUB') return 'CNSUB';
    if (u === 'HDR10+') return 'HDR10P';
    if (u === 'DTS:X') return 'DTSX';
    if (u === 'DTS-HD MA' || u === 'DTS-HD') return 'DTSHDMA';
    return u;
  }

  function tokenDisplayLabel(rawTok) {
    const neg = rawTok.startsWith('!');
    const base = neg ? rawTok.slice(1) : rawTok;
    return TOKEN_LABEL_MAP[base] || base;
  }

  function autoNameForTokens(tokens, fallbackIdx) {
    const incs = (tokens || []).filter(t => !t.startsWith('!')).map(tokenDisplayLabel);
    if (incs.length === 0) {
      const excs = (tokens || []).filter(t => t.startsWith('!')).map(tokenDisplayLabel);
      if (excs.length) return '排除 ' + excs.slice(0, 2).join('·');
      return `优先级 ${String((fallbackIdx || 0) + 1).padStart(2, '0')}`;
    }
    return incs.slice(0, 3).join(' · ');
  }

  function normalizeRuleForUI(raw) {
    const r = clone(raw || {});
    if (r.enabled === undefined) r.enabled = true;
    r.name = r.name || '未命名规则';
    r.description = r.description || '';
    r.source_priority = r.source_priority || '';
    r.include = r.include || '';
    r.exclude = r.exclude || '';
    r.min_resolution = r.min_resolution || '';
    r.strict_tier_match = !!r.strict_tier_match;
    r.only_free = !!r.only_free;
    r.min_seeders = Number(r.min_seeders) || 0;
    r.min_size_gb = Number(r.min_size_gb) || 0;
    r.max_size_gb = Number(r.max_size_gb) || 0;
    if (Array.isArray(r.dimension_ranks) && r.dimension_ranks.length > 0) {
      r.dimension_ranks = r.dimension_ranks.map(d => ({
        key: d.key || '',
        name: d.name || d.key || '',
        enabled: d.enabled !== false,
        order: Array.isArray(d.order) ? d.order.slice() : [],
        excluded: Array.isArray(d.excluded) ? d.excluded.slice() : [],
      }));
    } else {
      r.dimension_ranks = [];
    }
    if (r.rule_mode !== 'matrix' && r.rule_mode !== 'tiers') {
      r.rule_mode = r.dimension_ranks.length > 0 ? 'matrix' : 'tiers';
    }

    if (Array.isArray(r.tier_items) && r.tier_items.length > 0) {
      r.tier_items = r.tier_items.map((ti, idx) => {
        const toks = (ti.tokens || []).map(normalizeToken).filter(Boolean);
        return {
          name: (ti.name || '').trim() || autoNameForTokens(toks, idx),
          enabled: ti.enabled !== false,
          tokens: Array.from(new Set(toks)),
        };
      });
    } else if (Array.isArray(r.priority_tiers) && r.priority_tiers.length > 0) {
      r.tier_items = r.priority_tiers.map((str, idx) => {
        const toks = String(str || '').split('&').map(normalizeToken).filter(Boolean);
        return {
          name: autoNameForTokens(toks, idx),
          enabled: true,
          tokens: Array.from(new Set(toks)),
        };
      });
    } else {
      r.tier_items = [];
    }
    return r;
  }

  function prepareRuleForSave(uiRule) {
    const r = clone(uiRule);
    r.tier_items = (r.tier_items || []).map((ti, idx) => ({
      name: (ti.name || '').trim() || autoNameForTokens(ti.tokens, idx),
      enabled: ti.enabled !== false,
      tokens: Array.from(new Set((ti.tokens || []).map(normalizeToken).filter(Boolean))),
    }));
    r.priority_tiers = r.tier_items
      .filter(ti => ti.enabled !== false && ti.tokens.length > 0)
      .map(ti => ti.tokens.join(' & '));
    r.rule_mode = r.rule_mode === 'matrix' ? 'matrix' : 'tiers';
    if (Array.isArray(r.dimension_ranks)) {
      r.dimension_ranks = r.dimension_ranks.map(d => ({
        key: d.key,
        name: d.name,
        enabled: d.enabled !== false,
        order: Array.isArray(d.order) ? d.order.filter(Boolean) : [],
        excluded: Array.isArray(d.excluded) ? d.excluded.filter(Boolean) : [],
      }));
    }
    r.sort_order = Array.isArray(r.sort_order) && r.sort_order.length
      ? r.sort_order
      : ['source', 'free', 'quality', 'seeders', 'size'];
    return r;
  }

  function splitKeywords(str) {
    return String(str || '')
      .split(/[,，;；\n]+/)
      .map(s => s.trim())
      .filter(Boolean);
  }

  function currentRule() {
    if (!settingsData || !Array.isArray(settingsData.rules) || !settingsData.rules.length) return null;
    if (activeRuleIdx < 0 || activeRuleIdx >= settingsData.rules.length) activeRuleIdx = 0;
    return settingsData.rules[activeRuleIdx];
  }

  // Real-time conflict & caveat detector
  function detectTierIssues(rule, tier) {
    const issues = [];
    if (!rule || !tier) return issues;
    const toks = tier.tokens || [];
    const incs = new Set(toks.filter(t => !t.startsWith('!')));
    const globalExcs = splitKeywords(rule.exclude).map(w => w.toLowerCase());

    // 1. Global exclude vs tier include conflict
    const tokenGlobalMap = {
      ISO: ['iso'],
      BDMV: ['bdmv'],
      BLU: ['iso', 'bdmv', '原盘', '蓝光原盘'],
      REMUX: ['remux'],
      WEBDL: ['web-dl', 'webdl'],
      H265: ['h265', 'x265', 'hevc'],
      H264: ['h264', 'x264', 'avc'],
      '720P': ['720p'],
      '1080P': ['1080p'],
      '4K': ['4k', '2160p'],
      '3D': ['3d'],
      MKV: ['mkv'],
      MP4: ['mp4'],
      TS: ['ts'],
      AVI: ['avi'],
    };
    incs.forEach(tok => {
      const aliases = tokenGlobalMap[tok] || [tok.toLowerCase()];
      const hit = globalExcs.find(g => aliases.includes(g));
      if (hit) {
        issues.push({
          level: 'err',
          msg: `冲突：本档要求包含「${tokenDisplayLabel(tok)}」，但全局规则已排除「${hit.toUpperCase()}」，该档将永远无法命中。`,
          fixLabel: `移除本档 ${tokenDisplayLabel(tok)}`,
          fixToken: tok,
        });
      }
    });

    // 2. Global min_resolution vs tier include conflict
    if (rule.min_resolution === '1080p' && incs.has('720P')) {
      issues.push({
        level: 'err',
        msg: '冲突：全局最低分辨率为 1080P，但本档要求包含「720P」，该档将永远无法命中。',
        fixLabel: '移除 720P',
        fixToken: '720P',
      });
    }
    if (rule.min_resolution === '2160p' && (incs.has('1080P') || incs.has('720P'))) {
      const bad = incs.has('1080P') ? '1080P' : '720P';
      issues.push({
        level: 'err',
        msg: `冲突：全局最低分辨率为 4K，但本档要求包含「${bad}」，该档将永远无法命中。`,
        fixLabel: `移除 ${bad}`,
        fixToken: bad,
      });
    }

    // 3. Mutually exclusive tokens both included
    const resIncs = ['4K', '1080P', '720P'].filter(k => incs.has(k));
    if (resIncs.length > 1) {
      issues.push({
        level: 'warn',
        msg: `互斥提醒：同档同时要求包含多个分辨率（${resIncs.join(' + ')}），单条资源通常只会有一种分辨率。`,
      });
    }
    if (incs.has('H265') && incs.has('H264')) {
      issues.push({
        level: 'warn',
        msg: '互斥提醒：同档同时包含 H265 与 H264，单条视频只会是一种编码。',
      });
    }
    if (incs.has('SDR') && (incs.has('HDR') || incs.has('HDR10P') || incs.has('DOLBY'))) {
      issues.push({
        level: 'warn',
        msg: '互斥提醒：同档同时包含 SDR 与 HDR/杜比视界，条件互相矛盾。',
      });
    }
    if (incs.has('REMUX') && incs.has('WEBDL')) {
      issues.push({
        level: 'warn',
        msg: '互斥提醒：同档同时包含 REMUX 与 WEB-DL，两者不会同时出现在同一资源。',
      });
    }

    // 4. Container format include caveat
    const containerIncs = ['MKV', 'MP4', 'M2TS', 'TS', 'AVI'].filter(k => incs.has(k));
    if (containerIncs.length > 0) {
      issues.push({
        level: 'info',
        msg: `格式提示：115 分享与 PT 标题通常不带 .${containerIncs[0].toLowerCase()} 后缀，设成「✓ 包含 ${containerIncs.join('/')}」容易漏抓正常资源；文件格式一般更适合点成「✕ 排除」。`,
      });
    }

    // 5. Pure Dolby Vision + HDR tip
    if (incs.has('DOLBY') && incs.has('HDR')) {
      issues.push({
        level: 'info',
        msg: '匹配提示：同时要求「杜比视界 + HDR」仅命中双层 DV，纯 DV（Profile 5）资源会跳过本档；建议将杜比视界与 HDR 分档。',
      });
    }

    return issues;
  }

  function getTokenState(tier, baseKey) {
    const toks = (tier && tier.tokens) || [];
    if (toks.includes(baseKey)) return 'inc';
    if (toks.includes('!' + baseKey)) return 'exc';
    return 'none';
  }

  function renderAlertsMarkup(issues) {
    if (!issues || !issues.length) return '';
    return `<div class="rw-alerts">${issues.map(iss => `
      <div class="rw-alert is-${iss.level}">
        <span>${esc(iss.msg)}</span>
        ${iss.fixToken ? `<button type="button" class="rw-alert-fix" onclick="rulesWorkbench.removeToken('${esc(iss.fixToken)}')">${esc(iss.fixLabel)}</button>` : ''}
      </div>
    `).join('')}</div>`;
  }

  function renderTierChipsMarkup(tokens) {
    return (tokens || []).length
      ? tokens.map(tok => {
          const neg = tok.startsWith('!');
          return `<span class="rw-chip-mini ${neg ? 'is-exc' : 'is-inc'}">${neg ? '✕' : '✓'} ${esc(tokenDisplayLabel(tok))}</span>`;
        }).join('')
      : '<span style="font-size:11.5px;color:var(--muted);">未选条件（右侧点击添加）</span>';
  }

  // Update only the active tier's chips, left row summary, count & bottom alert dock
  // without rebuilding the drawer DOM — guarantees zero scroll/layout jump!
  function patchSelectedTierInPlace() {
    const r = currentRule();
    const ti = r && r.tier_items ? r.tier_items[selectedTierIdx] : null;
    if (!r || !ti) return render();

    const host = document.getElementById('sySubRulesPluginBody');
    if (!host) return;

    // 1. Update tri-state chips in right drawer in-place
    host.querySelectorAll('.rw-tri-chip[data-tok]').forEach(btn => {
      const key = btn.dataset.tok;
      const st = getTokenState(ti, key);
      btn.classList.toggle('st-inc', st === 'inc');
      btn.classList.toggle('st-exc', st === 'exc');
      const symEl = btn.querySelector('.rw-tri-sym');
      if (symEl) symEl.textContent = st === 'inc' ? '✓' : (st === 'exc' ? '✕' : '—');
      btn.title = `当前：${st === 'inc' ? '包含（再点切排除）' : st === 'exc' ? '排除（再点切不限）' : '不限（点击切包含）'}`;
    });

    // 2. Sync name input if not currently focused
    const nameInp = document.getElementById('rwTierNameInput');
    if (nameInp && document.activeElement !== nameInp && nameInp.value !== ti.name) {
      nameInp.value = ti.name;
    }

    // 3. Update bottom alert dock (below scroll region — never shifts chips above!)
    const issues = detectTierIssues(r, ti);
    const dock = document.getElementById('rwDrawerAlertsDock');
    if (dock) dock.innerHTML = renderAlertsMarkup(issues);

    // 4. Update selected count in drawer footer
    const cntEl = document.getElementById('rwDrawerSelCount');
    if (cntEl) cntEl.textContent = String((ti.tokens || []).length);

    // 5. Update dirty dot in topbar
    const dirtySlot = document.getElementById('rwSaveDirtySlot');
    if (dirtySlot) {
      dirtySlot.innerHTML = dirty ? ' <span class="rw-dirty-dot" title="有未保存更改"></span>' : '';
    }

    // 6. Update matching row on the left list in-place
    const row = host.querySelector(`.rw-tier-row[data-tier-idx="${selectedTierIdx}"]`);
    if (row) {
      const rowName = row.querySelector('.rw-tier-name');
      if (rowName) {
        rowName.textContent = ti.name || `优先级 ${String(selectedTierIdx + 1).padStart(2, '0')}`;
        rowName.title = ti.name || '';
      }
      const rowChips = row.querySelector('.rw-tier-chips');
      if (rowChips) rowChips.innerHTML = renderTierChipsMarkup(ti.tokens);
      const warnSlot = row.querySelector('.rw-tier-warn-slot');
      if (warnSlot) {
        const hasErr = issues.some(x => x.level === 'err');
        const hasWarn = !hasErr && issues.some(x => x.level === 'warn');
        warnSlot.innerHTML = hasErr
          ? `<span class="rw-tier-warn-dot" style="background:var(--danger-soft);color:var(--danger);" title="${esc(issues[0].msg)}">! 冲突</span>`
          : (hasWarn ? `<span class="rw-tier-warn-dot" title="${esc(issues[0].msg)}">⚠ 提醒</span>` : '');
      }
    }
  }

  function cycleToken(baseKey) {
    const r = currentRule();
    if (!r || !r.tier_items[selectedTierIdx]) return;
    const ti = r.tier_items[selectedTierIdx];
    const oldNameAuto = autoNameForTokens(ti.tokens, selectedTierIdx);
    const curState = getTokenState(ti, baseKey);
    ti.tokens = ti.tokens.filter(t => t !== baseKey && t !== '!' + baseKey);
    if (curState === 'none') {
      ti.tokens.push(baseKey);
    } else if (curState === 'inc') {
      ti.tokens.push('!' + baseKey);
    }
    // If tier name was still auto-generated, update it nicely
    if (!ti.name || ti.name === oldNameAuto || /^优先级\s*\d+$/.test(ti.name)) {
      ti.name = autoNameForTokens(ti.tokens, selectedTierIdx);
    }
    dirty = true;
    patchSelectedTierInPlace();
  }

  function removeTokenFromSelected(tok) {
    const r = currentRule();
    if (!r || !r.tier_items[selectedTierIdx]) return;
    const ti = r.tier_items[selectedTierIdx];
    ti.tokens = ti.tokens.filter(t => t !== tok && t !== '!' + tok);
    dirty = true;
    patchSelectedTierInPlace();
  }

  async function ensureLoaded(targetRuleNameOrIdx) {
    settingsData = await window.api('/api/sy/settings');
    if (!Array.isArray(settingsData.rules)) settingsData.rules = [];
    settingsData.rules = settingsData.rules.map(normalizeRuleForUI);
    if (settingsData.rules.length === 0) {
      // Seed with clean quality template draft so the workbench isn't blank on first open
      const tpl = clone(RULE_TEMPLATES[1].rule);
      settingsData.rules.push(normalizeRuleForUI(tpl));
      if (!settingsData.default_rule) settingsData.default_rule = tpl.name;
      dirty = true;
    } else {
      dirty = false;
    }

    if (typeof targetRuleNameOrIdx === 'number' && targetRuleNameOrIdx >= 0 && targetRuleNameOrIdx < settingsData.rules.length) {
      activeRuleIdx = targetRuleNameOrIdx;
    } else if (typeof targetRuleNameOrIdx === 'string' && targetRuleNameOrIdx) {
      const found = settingsData.rules.findIndex(r => r.name === targetRuleNameOrIdx);
      activeRuleIdx = found >= 0 ? found : 0;
    } else if (settingsData.default_rule) {
      const defIdx = settingsData.rules.findIndex(r => r.name === settingsData.default_rule);
      activeRuleIdx = defIdx >= 0 ? defIdx : 0;
    } else {
      activeRuleIdx = 0;
    }
    selectedTierIdx = 0;
    tierSearchQuery = '';
    globalEditExpanded = false;
    activeSubModal = '';
  }

  async function saveAll(toastMsg) {
    if (!settingsData) return;
    // Validate unique non-empty names
    const names = new Set();
    for (const r of settingsData.rules) {
      const nm = (r.name || '').trim();
      if (!nm) {
        window.toast('规则组名称不能为空');
        return false;
      }
      if (names.has(nm)) {
        window.toast(`规则组名称重复：「${nm}」，请修改后再保存`);
        return false;
      }
      names.add(nm);
    }
    const payload = clone(settingsData);
    payload.rules = payload.rules.map(prepareRuleForSave);
    if (payload.default_rule && !names.has(payload.default_rule)) {
      payload.default_rule = payload.rules[0] ? payload.rules[0].name : '';
    }
    try {
      const saved = await window.api('/api/sy/settings', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      settingsData = saved || payload;
      settingsData.rules = (settingsData.rules || []).map(normalizeRuleForUI);
      dirty = false;
      window.toast(toastMsg || '订阅规则已保存');
      window.dispatchEvent(new CustomEvent('skystrm:sy-settings-updated', { detail: settingsData }));
      if (typeof window.loadPlugins === 'function') {
        try { window.loadPlugins(); } catch {}
      }
      render();
      return true;
    } catch (e) {
      window.toast('保存失败：' + (e.message || e));
      return false;
    }
  }

  function closeWorkbench() {
    if (dirty && !confirm('当前有未保存的规则修改，确定直接关闭吗？')) return;
    const mask = document.getElementById('sySubRulesPluginModal');
    if (mask) mask.classList.add('hidden');
    activeSubModal = '';
  }

  function parseSampleLines(text) {
    const lines = String(text || '').split(/\r?\n/).map(s => s.trim()).filter(Boolean);
    return lines.map(line => {
      const parts = line.split('|').map(s => s.trim());
      return {
        title: parts[0] || '',
        provider: (parts[1] || '115').toLowerCase() === 'pt' ? 'pt' : '115',
        pt_promo: parts[2] || '',
        pt_seeders: Number(parts[3]) || 0,
        pt_size_gb: Number(parts[4]) || 0,
      };
    }).filter(x => x.title);
  }

  async function runDryTest() {
    const r = currentRule();
    if (!r) return;
    testRunning = true;
    testError = '';
    testResult = null;
    render();
    try {
      const body = { rule: prepareRuleForSave(r) };
      if (testTab === 'samples') {
        const samples = parseSampleLines(testSampleText);
        if (!samples.length) throw new Error('请至少输入一条测试资源标题');
        body.samples = samples;
      } else {
        const kw = (testLiveKeyword || '').trim();
        if (!kw) throw new Error('请输入要试算搜索的片名');
        body.keyword = kw;
        body.kind = testLiveKind;
      }
      testResult = await window.api('/api/sy/rules/test', {
        method: 'POST',
        body: JSON.stringify(body),
      });
    } catch (e) {
      testError = e.message || String(e);
    } finally {
      testRunning = false;
      render();
    }
  }

  function renderSubModal() {
    if (!activeSubModal) return '';
    if (activeSubModal === 'test') {
      const res = testResult;
      return `
        <div class="rw-submodal-mask" onclick="if(event.target===this)rulesWorkbench.closeSubModal()">
          <div class="rw-submodal">
            <div class="rw-submodal-head">
              <h3>🧪 规则试算 · 所见即所得验证当前规则</h3>
              <button type="button" class="rw-btn rw-btn-icon" onclick="rulesWorkbench.closeSubModal()">✕</button>
            </div>
            <div class="rw-submodal-body">
              <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;">
                <div class="rw-tabs-seg">
                  <button type="button" class="${testTab === 'samples' ? 'active' : ''}" onclick="rulesWorkbench.setTestTab('samples')">📋 粘贴标题试算（毫秒级）</button>
                  <button type="button" class="${testTab === 'live' ? 'active' : ''}" onclick="rulesWorkbench.setTestTab('live')">🌐 拉取真实搜索结果试算</button>
                </div>
                <span style="font-size:12px;color:var(--muted);">无需先保存，直接使用右侧当前草稿规则试算</span>
              </div>
              ${testTab === 'samples' ? `
                <div class="rw-field">
                  <div style="display:flex;align-items:center;justify-content:space-between;">
                    <span>每行一条测试资源（格式：<code>标题</code> 或 <code>标题 | 115或pt | 促销如Free | 做种数 | 体积GB</code>）</span>
                    <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.resetTestSamples()">重置示例</button>
                  </div>
                  <textarea rows="6" oninput="rulesWorkbench.setTestSampleText(this.value)" style="font-family:ui-monospace,Consolas,monospace;font-size:12px;line-height:1.5;">${esc(testSampleText)}</textarea>
                </div>
              ` : `
                <div style="display:flex;gap:8px;flex-wrap:wrap;align-items:flex-end;">
                  <div class="rw-field" style="flex:1;min-width:200px;">
                    <span>搜索片名（从已配置的 115 搜索源与 PT 站点实时拉取）</span>
                    <input type="text" value="${esc(testLiveKeyword)}" placeholder="例如：凡人修仙传、沙丘2" oninput="rulesWorkbench.setTestLiveKeyword(this.value)" onkeydown="if(event.key==='Enter')rulesWorkbench.runDryTest()" />
                  </div>
                  <div class="rw-field" style="width:120px;">
                    <span>类型</span>
                    <select onchange="rulesWorkbench.setTestLiveKind(this.value)">
                      <option value="" ${testLiveKind === '' ? 'selected' : ''}>全部</option>
                      <option value="tv" ${testLiveKind === 'tv' ? 'selected' : ''}>电视剧/动漫</option>
                      <option value="movie" ${testLiveKind === 'movie' ? 'selected' : ''}>电影</option>
                    </select>
                  </div>
                </div>
              `}
              <div style="display:flex;align-items:center;gap:10px;">
                <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.runDryTest()" ${testRunning ? 'disabled' : ''}>
                  ${ICONS.flask} ${testRunning ? '试算中…' : '立即开始试算'}
                </button>
                ${testError ? `<span style="font-size:12.5px;color:var(--danger);font-weight:600;">${esc(testError)}</span>` : ''}
              </div>
              ${res ? `
                <div class="rw-test-summary">
                  <span>共检测 <b>${res.total}</b> 条资源</span>
                  <span class="rw-pill rw-pill-ok">✓ 保留 ${res.kept_count} 条</span>
                  <span class="rw-pill" style="background:var(--danger-soft);color:var(--danger);">✕ 过滤 ${res.rejected_count} 条</span>
                  ${res.total === 0 ? '<span style="color:var(--muted);">（未搜索到候选资源，请换个片名或检查搜索源配置）</span>' : ''}
                </div>
                <div class="rw-test-list">
                  ${(res.results || []).map(item => `
                    <div class="rw-test-row ${item.kept ? 'is-kept' : 'is-rej'}">
                      <div style="display:flex;align-items:flex-start;gap:10px;min-width:0;flex:1;">
                        <span class="rw-rank-badge ${item.kept ? (item.rank === 1 ? 'is-top' : 'is-kept') : 'is-rej'}">
                          ${item.kept ? ('#' + item.rank) : '✕'}
                        </span>
                        <div style="min-width:0;flex:1;">
                          <div class="rw-test-title">${esc(item.title)}</div>
                          <div class="rw-test-meta">
                            <span class="rw-pill ${item.provider === 'pt' ? 'rw-pill-purple' : 'rw-pill-primary'}">${item.provider === 'pt' ? ('PT' + (item.pt_promo ? ' · ' + item.pt_promo : '')) : '115 网盘'}</span>
                            ${item.pt_seeders ? `<span>做种 ${item.pt_seeders}</span>` : ''}
                            ${item.pt_size_gb ? `<span>${item.pt_size_gb.toFixed(1)} GB</span>` : ''}
                            ${item.kept ? (
                              item.matched_summary
                                ? `<span class="rw-pill rw-pill-ok">命中：${esc(item.matched_summary)}</span>`
                                : (item.matched_tier_index > 0
                                  ? `<span class="rw-pill rw-pill-ok">命中 ${String(item.matched_tier_index).padStart(2, '0')} · ${esc(item.matched_tier_name || '')}</span>`
                                  : '<span class="rw-pill rw-pill-off">未命中档位（兜底保留）</span>')
                            ) : `<span class="rw-pill" style="background:var(--danger-soft);color:var(--danger);">${esc(item.reject_reason)}</span>`}
                          </div>
                        </div>
                      </div>
                      ${item.kept ? `<span style="font-size:11.5px;color:var(--muted);white-space:nowrap;font-variant-numeric:tabular-nums;" title="总分 = 优先级档位 + 分辨率 + 细项微调加分">得分 ${item.total_score}${item.fine_score ? ` (细项+${item.fine_score})` : ''}</span>` : ''}
                    </div>
                  `).join('')}
                </div>
              ` : ''}
            </div>
          </div>
        </div>`;
    }

    if (activeSubModal === 'help') {
      return `
        <div class="rw-submodal-mask" onclick="if(event.target===this)rulesWorkbench.closeSubModal()">
          <div class="rw-submodal">
            <div class="rw-submodal-head">
              <h3>❓ 订阅规则使用说明</h3>
              <button type="button" class="rw-btn rw-btn-icon" onclick="rulesWorkbench.closeSubModal()">✕</button>
            </div>
            <div class="rw-submodal-body">
              <div class="rw-help-grid">
                <div class="rw-help-card">
                  <h4>1. 三态点击逻辑（包含 / 排除 / 不限）</h4>
                  <p>在右侧编辑抽屉点击任意标签会循环切换：<b>— 不限制</b> → <b style="color:var(--primary);">✓ 包含</b> → <b style="color:var(--danger);">✕ 排除</b>。同一优先级档位内的多个条件为 <b>AND（同时满足）</b> 关系。</p>
                </div>
                <div class="rw-help-card">
                  <h4>2. 优先级从上到下依次匹配</h4>
                  <p>编号越靠前（01 → 02 → ...）权重越高，拖动 ⋮⋮ 可随时排序。命中第 1 档的资源会自动排在最前被自动转存或推送下载。</p>
                </div>
                <div class="rw-help-card">
                  <h4>3. 全局排除与词边界防误杀</h4>
                  <p>全局排除会先于所有档位拦截资源（例如 Emby 302 推荐全局排除 <b>ISO、BDMV</b> 原盘）。后端已对 <code>ISO / TS / CAM / AVI</code> 等短词启用词边界匹配，不会误杀 <code>Episode</code> 或 <code>DTS</code>。</p>
                </div>
                <div class="rw-help-card">
                  <h4>4. 文件格式与兜底/严格模式</h4>
                  <p>网盘分享与 PT 标题通常不带 <code>.mkv / .mp4</code> 后缀，文件格式建议多用于「✕ 排除」。若不希望抓取未命中任何档位的资源，可将全局匹配模式切换为<b>严格模式</b>。</p>
                </div>
              </div>
              <div style="display:flex;justify-content:flex-end;">
                <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.closeSubModal()">我知道了</button>
              </div>
            </div>
          </div>
        </div>`;
    }

    if (activeSubModal === 'import') {
      const cur = currentRule();
      const jsonStr = cur ? JSON.stringify(prepareRuleForSave(cur), null, 2) : '{}';
      return `
        <div class="rw-submodal-mask" onclick="if(event.target===this)rulesWorkbench.closeSubModal()">
          <div class="rw-submodal">
            <div class="rw-submodal-head">
              <h3>📥 导入 / 导出订阅规则</h3>
              <button type="button" class="rw-btn rw-btn-icon" onclick="rulesWorkbench.closeSubModal()">✕</button>
            </div>
            <div class="rw-submodal-body">
              
              <div class="rw-field">
                <div style="display:flex;align-items:center;justify-content:space-between;">
                  <span>JSON 规则组导入 / 导出（可直接复制备份或粘贴他人分享的规则 JSON）</span>
                  <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.copyExportJSON()">📋 复制当前 JSON</button>
                </div>
                <textarea id="rwJsonImportArea" rows="10" style="font-family:ui-monospace,Consolas,monospace;font-size:12px;line-height:1.45;">${esc(jsonStr)}</textarea>
              </div>
              <div style="display:flex;justify-content:flex-end;gap:8px;">
                <button type="button" class="rw-btn" onclick="rulesWorkbench.closeSubModal()">关闭</button>
                <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.importFromJSON()">导入为新规则组</button>
              </div>
            </div>
          </div>
        </div>`;
    }
    return '';
  }

  function render() {
    const host = document.getElementById('sySubRulesPluginBody');
    if (!host || !settingsData) return;

    const prevMainScroll = host.querySelector('.rw-main')?.scrollTop || 0;
    const prevDrawerScroll = host.querySelector('.rw-drawer-scroll')?.scrollTop || 0;
    const prevBodyScroll = host.querySelector('.rw-body')?.scrollTop || 0;

    const rules = settingsData.rules || [];
    const r = currentRule();
    if (!r) return;

    const isMatrix = r.rule_mode === 'matrix';
    const dims = r.dimension_ranks || [];
    const tiers = r.tier_items || [];
    if (selectedTierIdx >= tiers.length) selectedTierIdx = Math.max(0, tiers.length - 1);
    const activeTier = tiers[selectedTierIdx] || null;
    const isDef = settingsData.default_rule === r.name;
    const isMovieDef = settingsData.movie_default_rule === r.name;
    const isTVDef = settingsData.tv_default_rule === r.name;

    const incKws = splitKeywords(r.include);
    const excKws = splitKeywords(r.exclude);
    const q = tierSearchQuery.trim().toLowerCase();

    const filteredTiers = tiers
      .map((ti, idx) => ({ ti, idx }))
      .filter(({ ti }) => {
        if (!q) return true;
        if ((ti.name || '').toLowerCase().includes(q)) return true;
        return (ti.tokens || []).some(t => tokenDisplayLabel(t).toLowerCase().includes(q) || t.toLowerCase().includes(q));
      });

    const activeIssues = activeTier ? detectTierIssues(r, activeTier) : [];
    const activeExcSet = new Set(excKws.map(w => w.toLowerCase()));
    const activeIncSet = new Set(incKws.map(w => w.toLowerCase()));

    host.innerHTML = `
      <div class="rw-shell" onclick="if(window.rulesWorkbench)rulesWorkbench.closeKwPicker()">
        <!-- Top Header -->
        <header class="rw-topbar">
          <div class="rw-topbar-left">
            <div class="rw-brand-badge">${ICONS.clapper}</div>
            <div class="rw-title-wrap">
              <div class="rw-title-row">
                <h2>订阅规则</h2>
                <span class="rw-subtitle">按优先级从高到低匹配资源，支持三态包含 / 排除条件、多规则组与实时试算</span>
              </div>
            </div>
          </div>
          <div class="rw-topbar-right">
            <button type="button" class="rw-btn rw-btn-soft" onclick="rulesWorkbench.openSubModal('test')">${ICONS.flask} 规则试算</button>
            <button type="button" class="rw-btn" onclick="rulesWorkbench.openSubModal('help')">${ICONS.help} 使用说明</button>
            <button type="button" class="rw-btn" onclick="rulesWorkbench.openSubModal('import')">${ICONS.upload} 导入 / 导出</button>
            <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.saveAll()">
              ${ICONS.save} 保存规则<span id="rwSaveDirtySlot">${dirty ? ' <span class="rw-dirty-dot" title="有未保存更改"></span>' : ''}</span>
            </button>
            <button type="button" class="rw-btn rw-btn-icon" onclick="rulesWorkbench.close()" title="关闭工作台">✕</button>
          </div>
        </header>

        <!-- Multi-Rule Group Switcher -->
        <div class="rw-groupbar">
          <div class="rw-group-tabs">
            ${rules.map((item, idx) => {
              const isAct = idx === activeRuleIdx;
              const isD = settingsData.default_rule === item.name;
              const isM = settingsData.movie_default_rule === item.name;
              const isT = settingsData.tv_default_rule === item.name;
              return `
                <button type="button" class="rw-group-pill ${isAct ? 'active' : ''} ${item.enabled === false ? 'disabled-rule' : ''}" onclick="rulesWorkbench.selectRule(${idx})">
                  ${isM ? '<span title="电影默认规则">🎬</span>' : ''}
                  ${isT ? '<span title="剧集默认规则">📺</span>' : ''}
                  ${isD ? '<span class="rw-group-star" title="通用兜底默认规则">★</span>' : ''}
                  <span>${esc(item.name)}</span>
                  <span class="rw-group-cnt">${item.rule_mode === 'matrix' ? ((item.dimension_ranks || []).length + '维') : (item.tier_items || []).length}</span>
                </button>`;
            }).join('')}
          </div>
          <div class="rw-group-ops">
            <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.createRule()">＋ 新建规则组</button>
            <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.duplicateCurrentRule()">❐ 复制</button>
            ${!isMovieDef ? `<button type="button" class="rw-btn rw-btn-sm rw-btn-soft" onclick="rulesWorkbench.setCurrentMovieDefault()">🎬 设为电影默认</button>` : ''}
            ${!isTVDef ? `<button type="button" class="rw-btn rw-btn-sm rw-btn-soft" onclick="rulesWorkbench.setCurrentTVDefault()">📺 设为剧集默认</button>` : ''}
            ${!isDef ? `<button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.setCurrentDefault()">★ 设为通用兜底</button>` : ''}
            ${rules.length > 1 ? `<button type="button" class="rw-btn rw-btn-sm rw-btn-danger" onclick="rulesWorkbench.deleteCurrentRule()">删除</button>` : ''}
          </div>
        </div>

        <!-- Split Workspace -->
        <div class="rw-body">
          <!-- Left Scrollable Column -->
          <div class="rw-main">
            <!-- Rule Hero Card -->
            <div class="rw-card rw-hero-card">
              <div class="rw-hero-left">
                <div class="rw-hero-icon">${ICONS.clapper}</div>
                <div class="rw-hero-info">
                  <div class="rw-hero-name-row">
                    <h3 class="rw-hero-name">${esc(r.name)}</h3>
                    <span class="rw-pill ${r.enabled !== false ? 'rw-pill-ok' : 'rw-pill-off'}">${r.enabled !== false ? '● 已启用' : '○ 已停用'}</span>
                    ${isMovieDef ? '<span class="rw-pill rw-pill-primary">🎬 电影默认</span>' : ''}
                    ${isTVDef ? '<span class="rw-pill rw-pill-purple">📺 剧集默认</span>' : ''}
                    ${isDef ? '<span class="rw-pill rw-pill-ok">★ 通用兜底</span>' : ''}
                    ${r.strict_tier_match ? '<span class="rw-pill rw-pill-warn">严格匹配</span>' : ''}
                  </div>
                  <div class="rw-hero-meta">
                    <span>来源渠道：<b>${esc(SOURCE_LABELS[r.source_priority] || '跟随全局策略')}</b></span>
                    <span class="rw-meta-sep">|</span>
                    <span>全局排除：<b>${excKws.length ? esc(excKws.join(', ')) : '无'}</b></span>
                    ${r.only_free ? '<span class="rw-meta-sep">|</span><span class="rw-pill rw-pill-ok">PT 仅免费</span>' : ''}
                    ${r.min_size_gb > 0 || r.max_size_gb > 0 ? `<span class="rw-meta-sep">|</span><span>体积：${r.min_size_gb || 0}~${r.max_size_gb ? r.max_size_gb + 'GB' : '不限'}</span>` : ''}
                  </div>
                </div>
              </div>
              <div class="rw-hero-right">
                <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.renameCurrentRule()">重命名</button>
                <button type="button" class="rw-sw ${r.enabled !== false ? 'on' : ''}" onclick="rulesWorkbench.toggleCurrentRuleEnabled()" title="启用 / 停用此规则组"></button>
              </div>
            </div>

            <!-- Global Rules Card -->
            <div class="rw-card">
              <div class="rw-sec-head">
                <div class="rw-sec-title">${ICONS.gear} 全局规则</div>
                <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.toggleGlobalEdit()">
                  ${ICONS.edit} ${globalEditExpanded ? '收起高级设置' : '编辑关键词与 PT 保护'}
                </button>
              </div>
              <div class="rw-global-grid">
                <div class="rw-global-row">
                  <div class="rw-global-item">
                    <span class="rw-global-label">必须包含：</span>
                    <div class="rw-tag-list">
                      ${incKws.length ? incKws.map(w => `
                        <span class="rw-kw-pill is-include">${esc(w)}<button type="button" class="rw-kw-x" onclick="rulesWorkbench.removeGlobalKw('include','${esc(w)}')" title="移除">×</button></span>
                      `).join('') : '<span style="color:var(--muted);">—</span>'}
                      <div class="rw-kw-add-wrap">
                        <button type="button" class="rw-kw-add-btn" onclick="event.stopPropagation();rulesWorkbench.toggleKwPicker('include')">＋ 添加</button>
                        ${openKwPicker === 'include' ? `
                          <div class="rw-kw-pop" onclick="event.stopPropagation()">
                            <div class="rw-kw-pop-head">
                              <span>选择或输入必须包含词</span>
                              <button type="button" class="rw-kw-x" onclick="rulesWorkbench.toggleKwPicker('')">✕</button>
                            </div>
                            <div class="rw-kw-pop-chips">
                              ${QUICK_INCLUDE_PRESETS.map(p => {
                                const on = activeIncSet.has(p.toLowerCase());
                                return `<button type="button" class="rw-quick-chip ${on ? 'added-inc' : ''}" onclick="rulesWorkbench.toggleGlobalKw('include','${esc(p)}')">${on ? '✓ ' : '+ '}${esc(p)}</button>`;
                              }).join('')}
                            </div>
                            <div class="rw-kw-pop-input">
                              <input id="rwKwPopInput" type="text" placeholder="输入自定义词，回车添加" onkeydown="if(event.key==='Enter'){event.preventDefault();rulesWorkbench.addCustomGlobalKw('include');}" />
                              <button type="button" class="rw-btn rw-btn-sm rw-btn-primary" onclick="rulesWorkbench.addCustomGlobalKw('include')">添加</button>
                            </div>
                          </div>
                        ` : ''}
                      </div>
                    </div>
                  </div>
                  <span class="rw-meta-sep">|</span>
                  <div class="rw-global-item">
                    <span class="rw-global-label">全局排除：</span>
                    <div class="rw-tag-list">
                      ${excKws.length ? excKws.map(w => `
                        <span class="rw-kw-pill is-exclude">${esc(w)}<button type="button" class="rw-kw-x" onclick="rulesWorkbench.removeGlobalKw('exclude','${esc(w)}')" title="移除">×</button></span>
                      `).join('') : '<span style="color:var(--muted);">—</span>'}
                      <div class="rw-kw-add-wrap">
                        <button type="button" class="rw-kw-add-btn is-exc" onclick="event.stopPropagation();rulesWorkbench.toggleKwPicker('exclude')">＋ 添加排除</button>
                        ${openKwPicker === 'exclude' ? `
                          <div class="rw-kw-pop" onclick="event.stopPropagation()">
                            <div class="rw-kw-pop-head">
                              <span>快捷勾选或输入全局排除词</span>
                              <button type="button" class="rw-kw-x" onclick="rulesWorkbench.toggleKwPicker('')">✕</button>
                            </div>
                            <div class="rw-kw-pop-chips">
                              ${QUICK_EXCLUDE_PRESETS.map(p => {
                                const on = activeExcSet.has(p.toLowerCase());
                                return `<button type="button" class="rw-quick-chip ${on ? 'added' : ''}" onclick="rulesWorkbench.toggleGlobalKw('exclude','${esc(p)}')">${on ? '✓ ' : '+ '}${esc(p)}</button>`;
                              }).join('')}
                            </div>
                            <div class="rw-kw-pop-input">
                              <input id="rwKwPopInput" type="text" placeholder="输入自定义排除词，回车添加" onkeydown="if(event.key==='Enter'){event.preventDefault();rulesWorkbench.addCustomGlobalKw('exclude');}" />
                              <button type="button" class="rw-btn rw-btn-sm rw-btn-primary" onclick="rulesWorkbench.addCustomGlobalKw('exclude')">添加</button>
                            </div>
                          </div>
                        ` : ''}
                      </div>
                    </div>
                  </div>
                </div>
                <div class="rw-global-row">
                  <div class="rw-global-item">
                    <span class="rw-global-label">最低分辨率：</span>
                    <select class="rw-inline-select" onchange="rulesWorkbench.setRuleField('min_resolution', this.value)">
                      ${Object.entries(MIN_RES_LABELS).map(([k, lbl]) => `<option value="${k}" ${r.min_resolution === k ? 'selected' : ''}>${lbl}</option>`).join('')}
                    </select>
                  </div>
                  <div class="rw-global-item">
                    <span class="rw-global-label">来源渠道：</span>
                    <select class="rw-inline-select" onchange="rulesWorkbench.setRuleField('source_priority', this.value)">
                      ${Object.entries(SOURCE_LABELS).map(([k, lbl]) => `<option value="${k}" ${r.source_priority === k ? 'selected' : ''}>${lbl}</option>`).join('')}
                    </select>
                  </div>
                  <div class="rw-global-item">
                    <span class="rw-global-label">未命中处理：</span>
                    <select class="rw-inline-select" onchange="rulesWorkbench.setRuleField('strict_tier_match', this.value === 'strict')">
                      <option value="fallback" ${!r.strict_tier_match ? 'selected' : ''}>兜底模式（按默认排序）</option>
                      <option value="strict" ${r.strict_tier_match ? 'selected' : ''}>严格模式（必须命中任一档）</option>
                    </select>
                  </div>
                </div>
              </div>

              ${globalEditExpanded ? `
                <div class="rw-global-editor">
                  <div class="rw-field">
                    <span>必须包含关键词（逗号分隔，留空不限）</span>
                    <input type="text" value="${esc(r.include)}" placeholder="例如：中字, 2160p" oninput="rulesWorkbench.setRuleField('include', this.value, true)" onblur="rulesWorkbench.refresh()" />
                  </div>
                  <div class="rw-field">
                    <span>全局排除关键词（逗号分隔，已内置词边界防误杀）</span>
                    <input type="text" value="${esc(r.exclude)}" placeholder="例如：H&R, ISO, BDMV, CAM" oninput="rulesWorkbench.setRuleField('exclude', this.value, true)" onblur="rulesWorkbench.refresh()" />
                    <div class="rw-quick-chips">
                      <span style="font-size:11px;color:var(--muted);">快捷排除：</span>
                      ${QUICK_EXCLUDE_PRESETS.map(p => {
                        const on = activeExcSet.has(p.toLowerCase());
                        return `<button type="button" class="rw-quick-chip ${on ? 'added' : ''}" onclick="rulesWorkbench.toggleQuickExclude('${esc(p)}')">${on ? '✓ ' : '+ '}${esc(p)}</button>`;
                      }).join('')}
                    </div>
                  </div>
                  <div class="rw-pt-guard-bar">
                    <label class="rw-check">
                      <input type="checkbox" ${r.only_free ? 'checked' : ''} onchange="rulesWorkbench.setRuleField('only_free', this.checked)" />
                      PT 仅抓取免费种（Free / 2xFree）
                    </label>
                    <label class="rw-check">
                      最低做种数
                      <input type="number" min="0" step="1" class="rw-num-inline" value="${r.min_seeders || 0}" onchange="rulesWorkbench.setRuleField('min_seeders', Math.max(0, parseInt(this.value,10)||0))" />
                    </label>
                    <label class="rw-check">
                      体积限制 (GB)
                      <input type="number" min="0" step="0.5" class="rw-num-inline" value="${r.min_size_gb || 0}" placeholder="最小" onchange="rulesWorkbench.setRuleField('min_size_gb', Math.max(0, parseFloat(this.value)||0))" />
                      <span>~</span>
                      <input type="number" min="0" step="1" class="rw-num-inline" value="${r.max_size_gb || 0}" placeholder="0=不限" onchange="rulesWorkbench.setRuleField('max_size_gb', Math.max(0, parseFloat(this.value)||0))" />
                    </label>
                  </div>
                  <div class="rw-field" style="grid-column:1 / -1;">
                    <span>规则说明（备注适用场景）</span>
                    <input type="text" value="${esc(r.description)}" placeholder="简短描述这套规则适用的剧集或电影类型" oninput="rulesWorkbench.setRuleField('description', this.value, true)" />
                  </div>
                </div>
              ` : ''}
            </div>

            <!-- Priority Section Card (Matrix Table OR Legacy Combination Tiers) -->
            <div class="rw-card">
              <div class="rw-sec-head">
                <div class="rw-sec-title">
                  ${ICONS.layers} ${isMatrix ? `维度优先级排序表 <span class="rw-pill rw-pill-primary">${dims.length} 维</span>` : `优先级规则 <span class="rw-pill rw-pill-primary">${tiers.length}</span>`}
                  <span style="font-size:11.5px;color:var(--muted);font-weight:500;">${isMatrix ? '从 01 到 13 逐行 PK · 行可上下拖 · 标签可左右拖 · 点 ＞ 切 ＝ 同级' : '越靠前权重越高 · 点击行即可在右侧编辑'}</span>
                </div>
                <div class="rw-tiers-controls">
                  <div class="rw-mode-seg" title="切换规则模式">
                    <button type="button" class="${isMatrix ? 'active' : ''}" onclick="rulesWorkbench.setRuleMode('matrix')">📊 维度排序表（＞）</button>
                    <button type="button" class="${!isMatrix ? 'active' : ''}" onclick="rulesWorkbench.setRuleMode('tiers')">📋 自定义组合档位</button>
                  </div>
                  ${isMatrix ? `
                    <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.resetDimDefaults('movie')" title="恢复电影默认 13 维排序">🎬 电影预设</button>
                    <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.resetDimDefaults('tv')" title="恢复剧集默认 13 维排序">📺 剧集预设</button>
                  ` : `
                    <div class="rw-search-box">
                      ${ICONS.search}
                      <input id="rwTierSearchInput" type="search" value="${esc(tierSearchQuery)}" placeholder="搜索规则名称或标签" oninput="rulesWorkbench.setTierSearch(this.value)" />
                    </div>
                    <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.addTier()">＋ 添加优先级</button>
                  `}
                </div>
              </div>

              ${isMatrix ? `
                <div class="rw-matrix-list" id="rwMatrixList">
                  ${dims.map((dim, di) => {
                    const flat = flattenDimOrder(dim.order);
                    const excls = dim.excluded || [];
                    return `
                      <div class="rw-mx-row ${dim.enabled === false ? 'is-disabled' : ''}" draggable="true" data-dim-idx="${di}">
                        <span class="rw-op-btn rw-op-drag" title="上下拖动调整维度权重顺序">${ICONS.grip}</span>
                        <span class="rw-tier-idx">${String(di + 1).padStart(2, '0')}</span>
                        <button type="button" class="rw-sw rw-sw-sm ${dim.enabled !== false ? 'on' : ''}"
                                onclick="rulesWorkbench.toggleDimEnabled(${di})"
                                title="启用 / 停用该维度"></button>
                        <span class="rw-mx-dim">${esc(dim.name || dim.key)}</span>
                        <div class="rw-mx-chain">
                          ${flat.map((it, ti) => `
                            <span class="rw-mx-tok ${ti === 0 ? 'is-first' : ''}" draggable="true" data-dim-idx="${di}" data-tok-idx="${ti}" title="左右拖动调整顺序；点右侧 × 移入排除">
                              <span>${esc(tokenDisplayLabel(it.tok))}</span>
                              <button type="button" class="rw-mx-tok-x" onclick="event.stopPropagation();rulesWorkbench.excludeDimToken(${di},${ti})" title="排除此项">×</button>
                            </span>
                            ${ti < flat.length - 1 ? `
                              <button type="button" class="rw-mx-op ${it.eqNext ? 'is-eq' : ''}"
                                      onclick="rulesWorkbench.toggleDimOp(${di},${ti})"
                                      title="${it.eqNext ? '当前：同级（＝），点击切换为严格优先（＞）' : '当前：严格优先（＞），点击切换为同级（＝）'}">
                                ${it.eqNext ? '＝' : '＞'}
                              </button>
                            ` : ''}
                          `).join('')}
                        </div>
                        ${excls.length ? `
                          <div class="rw-mx-excl-wrap">
                            <span style="font-size:11px;color:var(--danger);font-weight:700;">排除:</span>
                            ${excls.map((tok, ei) => `
                              <button type="button" class="rw-mx-excl-pill" onclick="rulesWorkbench.restoreDimToken(${di},${ei})" title="点击恢复回排序链">✕ ${esc(tokenDisplayLabel(tok))}</button>
                            `).join('')}
                          </div>
                        ` : ''}
                      </div>`;
                  }).join('')}
                </div>
              ` : `
                <div class="rw-tier-list" id="rwTierList">
                  ${filteredTiers.length ? filteredTiers.map(({ ti, idx }) => {
                    const isSel = idx === selectedTierIdx;
                    const rowIssues = detectTierIssues(r, ti);
                    const hasErr = rowIssues.some(x => x.level === 'err');
                    const hasWarn = !hasErr && rowIssues.some(x => x.level === 'warn');
                    return `
                      <div class="rw-tier-row ${isSel ? 'selected' : ''} ${ti.enabled === false ? 'is-disabled' : ''}"
                           draggable="true" data-tier-idx="${idx}"
                           onclick="rulesWorkbench.selectTier(${idx})">
                        <span class="rw-tier-idx">${String(idx + 1).padStart(2, '0')}</span>
                        <button type="button" class="rw-sw rw-sw-sm ${ti.enabled !== false ? 'on' : ''}"
                                onclick="event.stopPropagation();rulesWorkbench.toggleTierEnabled(${idx})"
                                title="启用 / 停用本档"></button>
                        <span class="rw-tier-name" title="${esc(ti.name)}">${esc(ti.name)}</span>
                        <div class="rw-tier-chips">
                          ${renderTierChipsMarkup(ti.tokens)}
                        </div>
                        <span class="rw-tier-warn-slot">${hasErr ? `<span class="rw-tier-warn-dot" style="background:var(--danger-soft);color:var(--danger);" title="${esc(rowIssues[0].msg)}">! 冲突</span>` : (hasWarn ? `<span class="rw-tier-warn-dot" title="${esc(rowIssues[0].msg)}">⚠ 提醒</span>` : '')}</span>
                        <div class="rw-tier-ops" onclick="event.stopPropagation()">
                          <span class="rw-op-btn rw-op-drag" title="拖拽调整优先级顺序">${ICONS.grip}</span>
                          <button type="button" class="rw-op-btn" onclick="rulesWorkbench.duplicateTier(${idx})" title="复制本档">${ICONS.copy}</button>
                          <button type="button" class="rw-op-btn" onclick="rulesWorkbench.selectTier(${idx}, true)" title="编辑本档">${ICONS.edit}</button>
                          <button type="button" class="rw-op-btn is-del" onclick="rulesWorkbench.removeTier(${idx})" title="删除本档">${ICONS.trash}</button>
                        </div>
                      </div>`;
                  }).join('') : `
                    <div style="padding:28px 16px;text-align:center;color:var(--muted);border:1px dashed var(--border);border-radius:10px;font-size:12.5px;">
                      ${tiers.length ? '未找到匹配的优先级档位' : '暂无优先级档位，点击右上角「＋ 添加优先级」或下方选择模板快速生成'}
                    </div>`}
                </div>
              `}
            </div>

            <!-- Rule Templates Section -->
            <div class="rw-card">
              <div class="rw-sec-head" style="margin-bottom:10px;">
                <div class="rw-sec-title">
                  ${ICONS.layers} 规则模板
                  <span style="font-size:11.5px;color:var(--muted);font-weight:500;">快速应用常用规则，支持一键套用并二次编辑</span>
                </div>
                
              </div>
              <div class="rw-tpl-grid">
                ${RULE_TEMPLATES.map(tpl => `
                  <div class="rw-tpl-card">
                    <div class="rw-tpl-ico ${tpl.color}">${ICONS[tpl.icon] || ICONS.star}</div>
                    <div class="rw-tpl-name">${esc(tpl.name)}</div>
                    <div class="rw-tpl-desc">${esc(tpl.shortDesc)}</div>
                    <button type="button" class="rw-tpl-btn" onclick="rulesWorkbench.applyTemplate('${tpl.id}')">使用模板</button>
                  </div>
                `).join('')}
              </div>
            </div>
          </div>

          <!-- Right Sticky Drawer: only shown in MP combination tiers mode -->
          ${!isMatrix ? `<aside class="rw-drawer">` : '<aside class="rw-drawer hidden">'}
            ${activeTier ? `
              <div class="rw-drawer-head">
                <div class="rw-drawer-title">
                  ${ICONS.edit}
                  <span>编辑优先级</span>
                  <span class="rw-pill rw-pill-primary">#${String(selectedTierIdx + 1).padStart(2, '0')}</span>
                </div>
                <button type="button" class="rw-btn rw-btn-sm" onclick="rulesWorkbench.clearSelectedTier()" title="清空本档所有已选标签">清空条件</button>
              </div>

              <div class="rw-drawer-scroll">
                <div class="rw-field">
                  <span>规则名称</span>
                  <input id="rwTierNameInput" type="text" value="${esc(activeTier.name)}" placeholder="例如：特效字幕 · 顶配" oninput="rulesWorkbench.setSelectedTierName(this.value)" />
                </div>

                <div class="rw-legend-bar">
                  <span>匹配条件（点击循环切换）</span>
                  <div class="rw-legend-pills">
                    <span class="rw-leg rw-leg-inc">✓ 包含</span>
                    <span class="rw-leg rw-leg-exc">✕ 排除</span>
                    <span class="rw-leg rw-leg-any">— 不限</span>
                  </div>
                </div>

                ${TOKEN_GROUPS.map(grp => `
                  <div class="rw-cat-block ${grp.accent ? 'is-accent-box' : ''}">
                    <div class="rw-cat-head">
                      <span class="rw-cat-label">${ICONS[grp.icon] || ''} ${esc(grp.title)}</span>
                      ${grp.badge ? `<span class="rw-pill rw-pill-purple">${esc(grp.badge)}</span>` : ''}
                    </div>
                    <div class="rw-tri-grid">
                      ${grp.items.map(it => {
                        const st = getTokenState(activeTier, it.key);
                        const sym = st === 'inc' ? '✓' : (st === 'exc' ? '✕' : '—');
                        return `
                          <button type="button" class="rw-tri-chip ${st !== 'none' ? 'st-' + st : ''}"
                                  data-tok="${it.key}"
                                  onclick="rulesWorkbench.cycleToken('${it.key}')"
                                  title="当前：${st === 'inc' ? '包含（再点切排除）' : st === 'exc' ? '排除（再点切不限）' : '不限（点击切包含）'}">
                            <span class="rw-tri-sym">${sym}</span>
                            <span>${esc(it.label)}</span>
                          </button>`;
                      }).join('')}
                    </div>
                  </div>
                `).join('')}
              </div>

              <div id="rwDrawerAlertsDock" class="rw-drawer-alerts-dock">${renderAlertsMarkup(activeIssues)}</div>

              <div class="rw-drawer-foot">
                <span style="font-size:11.5px;color:var(--muted);">已选 <b id="rwDrawerSelCount">${(activeTier.tokens || []).length}</b> 项条件</span>
                <div style="display:flex;gap:8px;">
                  <button type="button" class="rw-btn" onclick="rulesWorkbench.close()">取消</button>
                  <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.saveAll()">💾 保存</button>
                </div>
              </div>
            ` : `
              <div class="rw-drawer-empty">
                <div style="font-size:32px;opacity:.5;">🎛</div>
                <div style="font-weight:700;color:var(--text);">暂无可编辑的优先级档位</div>
                <div style="font-size:12px;">点击左侧「＋ 添加优先级」或选择一个模板即可开始配置。</div>
                <button type="button" class="rw-btn rw-btn-primary" onclick="rulesWorkbench.addTier()">＋ 添加优先级</button>
              </div>
            `}
          </aside>
        </div>

        ${renderSubModal()}
      </div>
    `;

    const nextMain = host.querySelector('.rw-main');
    const nextDrawer = host.querySelector('.rw-drawer-scroll');
    const nextBody = host.querySelector('.rw-body');
    if (nextMain) nextMain.scrollTop = prevMainScroll;
    if (nextDrawer) nextDrawer.scrollTop = prevDrawerScroll;
    if (nextBody) nextBody.scrollTop = prevBodyScroll;

    bindTierDragEvents();
    bindMatrixDragEvents();
  }

  let dragDimIdx = -1;
  let dragTokInfo = null; // { dimIdx, tokIdx }

  function bindMatrixDragEvents() {
    const list = document.getElementById('rwMatrixList');
    if (!list) return;

    // 1. Token horizontal drag inside each dimension row
    list.querySelectorAll('.rw-mx-tok[draggable="true"]').forEach(tokEl => {
      tokEl.addEventListener('dragstart', e => {
        e.stopPropagation();
        dragDimIdx = -1;
        dragTokInfo = { dimIdx: Number(tokEl.dataset.dimIdx), tokIdx: Number(tokEl.dataset.tokIdx) };
        tokEl.classList.add('is-tok-dragging');
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', 'tok'); } catch {}
      });
      tokEl.addEventListener('dragend', e => {
        e.stopPropagation();
        dragTokInfo = null;
        tokEl.classList.remove('is-tok-dragging');
        list.querySelectorAll('.is-tok-over').forEach(el => el.classList.remove('is-tok-over'));
      });
      tokEl.addEventListener('dragover', e => {
        if (!dragTokInfo) return;
        const dIdx = Number(tokEl.dataset.dimIdx);
        const tIdx = Number(tokEl.dataset.tokIdx);
        if (dIdx !== dragTokInfo.dimIdx || tIdx === dragTokInfo.tokIdx) return;
        e.preventDefault();
        e.stopPropagation();
        e.dataTransfer.dropEffect = 'move';
        tokEl.classList.add('is-tok-over');
      });
      tokEl.addEventListener('dragleave', () => tokEl.classList.remove('is-tok-over'));
      tokEl.addEventListener('drop', e => {
        if (!dragTokInfo) return;
        const dIdx = Number(tokEl.dataset.dimIdx);
        const tIdx = Number(tokEl.dataset.tokIdx);
        if (dIdx !== dragTokInfo.dimIdx || tIdx === dragTokInfo.tokIdx) return;
        e.preventDefault();
        e.stopPropagation();
        tokEl.classList.remove('is-tok-over');
        const r = currentRule();
        if (!r || !r.dimension_ranks[dIdx]) return;
        const flat = flattenDimOrder(r.dimension_ranks[dIdx].order);
        const [moved] = flat.splice(dragTokInfo.tokIdx, 1);
        moved.eqNext = false;
        flat.splice(tIdx, 0, moved);
        if (flat.length) flat[flat.length - 1].eqNext = false;
        r.dimension_ranks[dIdx].order = unflattenDimOrder(flat);
        dirty = true;
        render();
      });
    });

    // 2. Dimension row vertical drag
    list.querySelectorAll('.rw-mx-row[draggable="true"]').forEach(row => {
      row.addEventListener('dragstart', e => {
        if (dragTokInfo) return;
        dragDimIdx = Number(row.dataset.dimIdx);
        row.classList.add('is-dragging');
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', 'dim'); } catch {}
      });
      row.addEventListener('dragend', () => {
        dragDimIdx = -1;
        row.classList.remove('is-dragging');
        list.querySelectorAll('.is-dragover').forEach(el => el.classList.remove('is-dragover'));
      });
      row.addEventListener('dragover', e => {
        if (dragTokInfo || dragDimIdx < 0) return;
        const targetIdx = Number(row.dataset.dimIdx);
        if (dragDimIdx === targetIdx) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        row.classList.add('is-dragover');
      });
      row.addEventListener('dragleave', () => row.classList.remove('is-dragover'));
      row.addEventListener('drop', e => {
        if (dragTokInfo || dragDimIdx < 0) return;
        const targetIdx = Number(row.dataset.dimIdx);
        if (dragDimIdx === targetIdx) return;
        e.preventDefault();
        row.classList.remove('is-dragover');
        const r = currentRule();
        if (!r || !r.dimension_ranks) return;
        const [moved] = r.dimension_ranks.splice(dragDimIdx, 1);
        r.dimension_ranks.splice(targetIdx, 0, moved);
        dirty = true;
        render();
      });
    });
  }

  function bindTierDragEvents() {
    const list = document.getElementById('rwTierList');
    if (!list) return;
    list.querySelectorAll('.rw-tier-row[draggable="true"]').forEach(row => {
      row.addEventListener('dragstart', e => {
        dragTierIdx = Number(row.dataset.tierIdx);
        row.classList.add('is-dragging');
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', String(dragTierIdx)); } catch {}
      });
      row.addEventListener('dragend', () => {
        dragTierIdx = -1;
        row.classList.remove('is-dragging');
        list.querySelectorAll('.is-dragover').forEach(el => el.classList.remove('is-dragover'));
      });
      row.addEventListener('dragover', e => {
        const targetIdx = Number(row.dataset.tierIdx);
        if (dragTierIdx < 0 || dragTierIdx === targetIdx) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        row.classList.add('is-dragover');
      });
      row.addEventListener('dragleave', () => row.classList.remove('is-dragover'));
      row.addEventListener('drop', e => {
        const targetIdx = Number(row.dataset.tierIdx);
        if (dragTierIdx < 0 || dragTierIdx === targetIdx) return;
        e.preventDefault();
        row.classList.remove('is-dragover');
        const r = currentRule();
        if (!r) return;
        const [moved] = r.tier_items.splice(dragTierIdx, 1);
        r.tier_items.splice(targetIdx, 0, moved);
        if (selectedTierIdx === dragTierIdx) selectedTierIdx = targetIdx;
        else if (dragTierIdx < selectedTierIdx && targetIdx >= selectedTierIdx) selectedTierIdx--;
        else if (dragTierIdx > selectedTierIdx && targetIdx <= selectedTierIdx) selectedTierIdx++;
        dirty = true;
        render();
      });
    });
  }

  // Close on Escape key
  document.addEventListener('keydown', e => {
    if (e.key !== 'Escape') return;
    const mask = document.getElementById('sySubRulesPluginModal');
    if (!mask || mask.classList.contains('hidden')) return;
    if (activeSubModal) {
      activeSubModal = '';
      render();
    } else {
      closeWorkbench();
    }
  });

  function uniqueRuleName(baseName) {
    const existing = new Set((settingsData.rules || []).map(r => r.name));
    if (!existing.has(baseName)) return baseName;
    for (let i = 2; i < 99; i++) {
      const cand = `${baseName} (${i})`;
      if (!existing.has(cand)) return cand;
    }
    return baseName + '_' + Date.now().toString(36);
  }

  window.rulesWorkbench = {
    async open(targetRuleNameOrIdx) {
      try {
        await ensureLoaded(targetRuleNameOrIdx);
        render();
        const mask = document.getElementById('sySubRulesPluginModal');
        if (mask) {
          mask.classList.remove('is-maximized');
          mask.classList.remove('hidden');
        }
      } catch (e) {
        window.toast('打开订阅规则工作台失败：' + (e.message || e));
      }
    },
    close: closeWorkbench,
    saveAll,
    selectRule(idx) {
      activeRuleIdx = idx;
      selectedTierIdx = 0;
      tierSearchQuery = '';
      render();
    },
    createRule() {
      const name = prompt('请输入新规则组名称（例如：国漫 60FPS 专用、电影 4K 极致）：', '');
      if (!name || !name.trim()) return;
      const fresh = normalizeRuleForUI({
        name: uniqueRuleName(name.trim()),
        description: '',
        enabled: true,
        rule_mode: 'matrix',
        source_priority: 'cloud_first',
        exclude: 'H&R',
        min_resolution: '1080p',
        dimension_ranks: buildDefaultDimensions(/剧|追更|番|漫/.test(name) ? 'tv' : 'movie'),
      });
      settingsData.rules.push(fresh);
      activeRuleIdx = settingsData.rules.length - 1;
      selectedTierIdx = 0;
      dirty = true;
      render();
    },
    duplicateCurrentRule() {
      const r = currentRule();
      if (!r) return;
      const copy = clone(r);
      copy.name = uniqueRuleName(r.name + ' 副本');
      settingsData.rules.push(copy);
      activeRuleIdx = settingsData.rules.length - 1;
      selectedTierIdx = 0;
      dirty = true;
      render();
    },
    renameCurrentRule() {
      const r = currentRule();
      if (!r) return;
      const next = prompt('修改规则组名称：', r.name);
      if (!next || !next.trim() || next.trim() === r.name) return;
      const trimmed = next.trim();
      if (settingsData.rules.some((x, i) => i !== activeRuleIdx && x.name === trimmed)) {
        return window.toast('已存在同名规则组');
      }
      if (settingsData.default_rule === r.name) settingsData.default_rule = trimmed;
      if (settingsData.movie_default_rule === r.name) settingsData.movie_default_rule = trimmed;
      if (settingsData.tv_default_rule === r.name) settingsData.tv_default_rule = trimmed;
      r.name = trimmed;
      dirty = true;
      render();
    },
    toggleCurrentRuleEnabled() {
      const r = currentRule();
      if (!r) return;
      r.enabled = r.enabled === false;
      dirty = true;
      render();
    },
    setCurrentDefault() {
      const r = currentRule();
      if (!r) return;
      settingsData.default_rule = r.name;
      dirty = true;
      render();
      window.toast(`已将「${r.name}」设为通用兜底规则（点击右上角保存生效）`);
    },
    setCurrentMovieDefault() {
      const r = currentRule();
      if (!r) return;
      settingsData.movie_default_rule = r.name;
      dirty = true;
      render();
      window.toast(`已将「${r.name}」设为电影默认规则（点击右上角保存生效）`);
    },
    setCurrentTVDefault() {
      const r = currentRule();
      if (!r) return;
      settingsData.tv_default_rule = r.name;
      dirty = true;
      render();
      window.toast(`已将「${r.name}」设为剧集默认规则（点击右上角保存生效）`);
    },
    deleteCurrentRule() {
      const r = currentRule();
      if (!r || settingsData.rules.length <= 1) return;
      if (!confirm(`确定删除规则组「${r.name}」吗？`)) return;
      settingsData.rules.splice(activeRuleIdx, 1);
      if (settingsData.default_rule === r.name) {
        settingsData.default_rule = settingsData.rules[0] ? settingsData.rules[0].name : '';
      }
      if (settingsData.movie_default_rule === r.name) settingsData.movie_default_rule = '';
      if (settingsData.tv_default_rule === r.name) settingsData.tv_default_rule = '';
      activeRuleIdx = Math.max(0, activeRuleIdx - 1);
      selectedTierIdx = 0;
      dirty = true;
      render();
    },
    toggleGlobalEdit() {
      globalEditExpanded = !globalEditExpanded;
      render();
    },
    setRuleField(key, val, silentRender) {
      const r = currentRule();
      if (!r) return;
      r[key] = val;
      dirty = true;
      if (!silentRender) render();
    },
    removeGlobalKw(field, kw) {
      const r = currentRule();
      if (!r) return;
      const next = splitKeywords(r[field]).filter(w => w.toLowerCase() !== kw.toLowerCase());
      r[field] = next.join(', ');
      dirty = true;
      render();
    },
    toggleQuickExclude(kw) {
      this.toggleGlobalKw('exclude', kw);
    },
    toggleKwPicker(field) {
      openKwPicker = openKwPicker === field ? '' : field;
      render();
      if (openKwPicker) {
        setTimeout(() => {
          const inp = document.getElementById('rwKwPopInput');
          if (inp) inp.focus();
        }, 20);
      }
    },
    closeKwPicker() {
      if (!openKwPicker) return;
      openKwPicker = '';
      render();
    },
    toggleGlobalKw(field, kw) {
      const r = currentRule();
      if (!r) return;
      const cur = splitKeywords(r[field]);
      const exists = cur.some(w => w.toLowerCase() === kw.toLowerCase());
      const next = exists
        ? cur.filter(w => w.toLowerCase() !== kw.toLowerCase())
        : [...cur, kw];
      r[field] = next.join(', ');
      dirty = true;
      render();
    },
    addCustomGlobalKw(field) {
      const inp = document.getElementById('rwKwPopInput');
      const raw = (inp ? inp.value : '').trim();
      if (!raw) return;
      const r = currentRule();
      if (!r) return;
      const cur = splitKeywords(r[field]);
      const seen = new Set(cur.map(w => w.toLowerCase()));
      splitKeywords(raw).forEach(w => {
        if (!seen.has(w.toLowerCase())) {
          seen.add(w.toLowerCase());
          cur.push(w);
        }
      });
      r[field] = cur.join(', ');
      dirty = true;
      render();
      setTimeout(() => {
        const nextInp = document.getElementById('rwKwPopInput');
        if (nextInp) nextInp.focus();
      }, 20);
    },
    setTierSearch(val) {
      const inp = document.getElementById('rwTierSearchInput');
      const pos = inp ? inp.selectionStart : val.length;
      tierSearchQuery = val;
      render();
      const next = document.getElementById('rwTierSearchInput');
      if (next) {
        next.focus();
        try { next.setSelectionRange(pos, pos); } catch {}
      }
    },
    refresh() {
      render();
    },
    setRuleMode(mode) {
      const r = currentRule();
      if (!r) return;
      r.rule_mode = mode === 'tiers' ? 'tiers' : 'matrix';
      if (r.rule_mode === 'matrix' && (!Array.isArray(r.dimension_ranks) || !r.dimension_ranks.length)) {
        const isTV = /剧|追更|番|漫/.test(r.name || '');
        r.dimension_ranks = buildDefaultDimensions(isTV ? 'tv' : 'movie');
      }
      dirty = true;
      render();
    },
    toggleDimEnabled(di) {
      const r = currentRule();
      if (!r || !r.dimension_ranks || !r.dimension_ranks[di]) return;
      r.dimension_ranks[di].enabled = r.dimension_ranks[di].enabled === false;
      dirty = true;
      render();
    },
    toggleDimOp(di, ti) {
      const r = currentRule();
      if (!r || !r.dimension_ranks || !r.dimension_ranks[di]) return;
      const flat = flattenDimOrder(r.dimension_ranks[di].order);
      if (ti < 0 || ti >= flat.length - 1) return;
      flat[ti].eqNext = !flat[ti].eqNext;
      r.dimension_ranks[di].order = unflattenDimOrder(flat);
      dirty = true;
      render();
    },
    excludeDimToken(di, ti) {
      const r = currentRule();
      if (!r || !r.dimension_ranks || !r.dimension_ranks[di]) return;
      const dim = r.dimension_ranks[di];
      const flat = flattenDimOrder(dim.order);
      if (ti < 0 || ti >= flat.length) return;
      const [removed] = flat.splice(ti, 1);
      if (flat.length) flat[flat.length - 1].eqNext = false;
      dim.order = unflattenDimOrder(flat);
      dim.excluded = Array.from(new Set([...(dim.excluded || []), removed.tok]));
      dirty = true;
      render();
    },
    restoreDimToken(di, ei) {
      const r = currentRule();
      if (!r || !r.dimension_ranks || !r.dimension_ranks[di]) return;
      const dim = r.dimension_ranks[di];
      if (!dim.excluded || ei < 0 || ei >= dim.excluded.length) return;
      const [tok] = dim.excluded.splice(ei, 1);
      const flat = flattenDimOrder(dim.order);
      flat.push({ tok, eqNext: false });
      dim.order = unflattenDimOrder(flat);
      dirty = true;
      render();
    },
    resetDimDefaults(kind) {
      const r = currentRule();
      if (!r) return;
      r.dimension_ranks = buildDefaultDimensions(kind);
      r.rule_mode = 'matrix';
      dirty = true;
      render();
      window.toast(kind === 'tv' ? '已套用剧集 13 维默认排序' : '已套用电影 13 维默认排序');
    },
    selectTier(idx, focusName) {
      selectedTierIdx = idx;
      render();
      if (focusName) {
        setTimeout(() => {
          const inp = document.getElementById('rwTierNameInput');
          if (inp) { inp.focus(); inp.select(); }
        }, 20);
      }
    },
    addTier() {
      const r = currentRule();
      if (!r) return;
      const ti = { name: '新优先级档位', enabled: true, tokens: ['4K', 'WEBDL', 'H265'] };
      r.tier_items.push(ti);
      selectedTierIdx = r.tier_items.length - 1;
      dirty = true;
      render();
      setTimeout(() => {
        const inp = document.getElementById('rwTierNameInput');
        if (inp) { inp.focus(); inp.select(); }
      }, 20);
    },
    duplicateTier(idx) {
      const r = currentRule();
      if (!r || !r.tier_items[idx]) return;
      const cp = clone(r.tier_items[idx]);
      cp.name = (cp.name || '优先级') + ' · 副本';
      r.tier_items.splice(idx + 1, 0, cp);
      selectedTierIdx = idx + 1;
      dirty = true;
      render();
    },
    removeTier(idx) {
      const r = currentRule();
      if (!r || !r.tier_items[idx]) return;
      r.tier_items.splice(idx, 1);
      if (selectedTierIdx >= r.tier_items.length) selectedTierIdx = Math.max(0, r.tier_items.length - 1);
      dirty = true;
      render();
    },
    toggleTierEnabled(idx) {
      const r = currentRule();
      if (!r || !r.tier_items[idx]) return;
      r.tier_items[idx].enabled = r.tier_items[idx].enabled === false;
      dirty = true;
      render();
    },
    setSelectedTierName(val) {
      const r = currentRule();
      if (!r || !r.tier_items[selectedTierIdx]) return;
      r.tier_items[selectedTierIdx].name = val;
      dirty = true;
      // Live update the left list row name without stealing input focus
      const row = document.querySelector(`.rw-tier-row[data-tier-idx="${selectedTierIdx}"] .rw-tier-name`);
      if (row) row.textContent = val || `优先级 ${String(selectedTierIdx + 1).padStart(2, '0')}`;
    },
    cycleToken,
    removeToken: removeTokenFromSelected,
    clearSelectedTier() {
      const r = currentRule();
      if (!r || !r.tier_items[selectedTierIdx]) return;
      r.tier_items[selectedTierIdx].tokens = [];
      dirty = true;
      patchSelectedTierInPlace();
    },
    applyTemplate(tplId) {
      const tpl = RULE_TEMPLATES.find(t => t.id === tplId);
      const r = currentRule();
      if (!tpl || !r) return;
      if (!confirm(`要将模板「${tpl.name}」的全局设置与 ${tpl.rule.tier_items.length} 档优先级应用到当前规则「${r.name}」吗？\n\n（如果想保留当前规则，可先点顶部「＋ 新建规则组」再套用模板）`)) return;
      const keepName = r.name;
      const next = normalizeRuleForUI(tpl.rule);
      next.name = keepName;
      settingsData.rules[activeRuleIdx] = next;
      selectedTierIdx = 0;
      dirty = true;
      render();
      window.toast(`已套用模板「${tpl.name}」，可继续微调后保存`);
    },
    importMPFull60() {
      const fresh = normalizeRuleForUI({
        name: uniqueRuleName('质量优先 (MP 60档)'),
        description: '完整导入自 多级规则：60 级 H265/60FPS + REMUX/4K WEB-DL/UHD/蓝光/1080P + 杜比/特效字幕优先级，排除 H&R / ISO / BDMV',
        enabled: true,
        source_priority: 'cloud_first',
        exclude: 'H&R',
        min_resolution: '1080p',
        priority_tiers: MP_WOBAO_FULL_TIERS,
      });
      settingsData.rules.push(fresh);
      activeRuleIdx = settingsData.rules.length - 1;
      selectedTierIdx = 0;
      activeSubModal = '';
      dirty = true;
      render();
      window.toast(`已创建 60 档规则组「${fresh.name}」，请点击保存生效`);
    },
    async copyExportJSON() {
      const area = document.getElementById('rwJsonImportArea');
      if (!area) return;
      try {
        if (navigator.clipboard && window.isSecureContext) {
          await navigator.clipboard.writeText(area.value);
        } else {
          area.select();
          document.execCommand('copy');
        }
        window.toast('已复制当前规则 JSON');
      } catch {
        window.toast('复制失败，请手动全选复制');
      }
    },
    importFromJSON() {
      const area = document.getElementById('rwJsonImportArea');
      if (!area) return;
      try {
        const parsed = JSON.parse(area.value);
        if (!parsed || typeof parsed !== 'object') throw new Error('JSON 格式无效');
        const next = normalizeRuleForUI(parsed);
        next.name = uniqueRuleName(next.name || '导入的规则');
        settingsData.rules.push(next);
        activeRuleIdx = settingsData.rules.length - 1;
        selectedTierIdx = 0;
        activeSubModal = '';
        dirty = true;
        render();
        window.toast(`已导入规则组「${next.name}」，请点击保存生效`);
      } catch (e) {
        window.toast('导入 JSON 失败：' + (e.message || e));
      }
    },
    openSubModal(kind) {
      activeSubModal = kind;
      if (kind === 'test' && !testResult) {
        // Auto-run sample test once on first open for instant gratification!
        runDryTest();
        return;
      }
      render();
    },
    closeSubModal() {
      activeSubModal = '';
      render();
    },
    setTestTab(tab) {
      testTab = tab;
      testResult = null;
      testError = '';
      render();
    },
    setTestSampleText(v) { testSampleText = v; },
    resetTestSamples() {
      testSampleText = DEFAULT_TEST_SAMPLES;
      render();
    },
    setTestLiveKeyword(v) { testLiveKeyword = v; },
    setTestLiveKind(v) { testLiveKind = v; },
    runDryTest,
  };
})();
