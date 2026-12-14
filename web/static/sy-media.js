(() => {
  'use strict';
  const el = id => document.getElementById(id);
  const on = (id, type, fn) => el(id).addEventListener(type, fn);
  const text = (id, value) => { el(id).textContent = value; };
  const dataOf = form => Object.fromEntries(new FormData(form));
  const issue = (id, message) => { text(id, message); el(id).classList.toggle('hidden', !message); };
  const open = id => el(id).showModal();
  const close = id => el(id).close();
  const providers = [['115','115网盘'],['aliyun','阿里云盘'],['123','123网盘'],['tianyi','天翼云盘'],['quark','夸克网盘'],['guangya','光鸭云盘']];
  const providerName = { ...Object.fromEntries(providers), pt: 'PT 站点' };
  const kindName = { movie: '电影', tv: '电视剧' };
  const genres = {
    movie: [[28,'动作'],[12,'冒险'],[16,'动画'],[35,'喜剧'],[80,'犯罪'],[99,'纪录片'],[18,'剧情'],[10751,'家庭'],[14,'奇幻'],[36,'历史'],[27,'恐怖'],[10402,'音乐'],[9648,'悬疑'],[10749,'爱情'],[878,'科幻'],[53,'惊悚'],[10752,'战争'],[37,'西部']],
    tv: [[10759,'动作与冒险'],[16,'动画'],[35,'喜剧'],[80,'犯罪'],[99,'纪录片'],[18,'剧情'],[10751,'家庭'],[10762,'儿童'],[9648,'悬疑'],[10763,'新闻'],[10764,'真人秀'],[10765,'科幻与奇幻'],[10766,'肥皂剧'],[10767,'脱口秀'],[10768,'战争与政治'],[37,'西部']],
  };
  const doubanCharts = {
    movie: [['hot','热门电影'],['realtime','实时热榜'],['top','Top 250'],['showing','正在上映'],['weekly','一周口碑榜']],
    tv: [['hot','热门剧集'],['realtime','实时热榜'],['chinese_weekly','华语口碑榜'],['global_weekly','全球口碑榜'],['domestic','华语剧集'],['american','欧美剧'],['korean','韩剧'],['japanese','日剧'],['animation','动画'],['show','热门综艺']],
  };
  const doubanBrowseSorts = [['hot','近期热门'],['','综合排序'],['R','最新上映'],['S','高分优先']];
  const doubanChartSorts = [['','默认排序'],['score_desc','评分降序'],['score_asc','评分升序'],['year_desc','年份降序'],['year_asc','年份升序']];
  const curYear = new Date().getFullYear();
  const doubanYears = [
    ['','全部'],
    ...Array.from({length: 6}, (_, i) => [String(curYear - i), String(curYear - i)]),
    ['2020年代','2020年代'],['2010年代','2010年代'],['2000年代','2000年代'],['90年代','90年代'],['80年代','80年代'],
  ];
  const doubanRegions = [['','全部'],['华语','华语'],['欧美','欧美'],['韩国','韩国'],['日本','日本'],['中国大陆','中国大陆'],['美国','美国'],['中国香港','中国香港'],['中国台湾','中国台湾'],['英国','英国'],['法国','法国'],['德国','德国'],['印度','印度']];
  const doubanGenres = [['','全部'],['喜剧','喜剧'],['爱情','爱情'],['动作','动作'],['科幻','科幻'],['动画','动画'],['悬疑','悬疑'],['犯罪','犯罪'],['惊悚','惊悚'],['冒险','冒险'],['音乐','音乐'],['历史','历史'],['奇幻','奇幻'],['恐怖','恐怖'],['战争','战争'],['传记','传记'],['纪录片','纪录片']];
  const doubanStatuses = [['','全部'],['in','已入库'],['out','未入库']];
  const state = {
    page: '', searchTab: 'search', subsTab: 'movie', catalog: [], catalogPage: 1, catalogRev: 0, subs: [], subsRev: 0,
    catalogMode: 'discover', catalogKeyword: '', catalogList: '',
    doubanKeyword: '', doubanList: '',
    doubanKind: 'movie', doubanChart: 'realtime', doubanBrowseSort: 'hot', doubanSort: '', doubanYear: '', doubanRegion: '', doubanGenre: '', doubanStatus: '', doubanMoreOpen: false,
    resources: new WeakMap(), requests: new WeakMap(), config: null, detail: null, follow: null, share: null, transfer: 0,
    channel: null, rule: null,
  };
  function options(items, first) {
    return (first ? '<option value="">' + esc(first) + '</option>' : '') + items.map(([key, label]) =>
      '<option value="' + esc(key) + '">' + esc(label) + '</option>').join('');
  }
  function selectTab(id, tab) {
    el(id).querySelectorAll('[data-tab]').forEach(button => button.setAttribute('aria-pressed', String(button.dataset.tab === tab)));
  }
  function hide(id, hidden) { el(id).classList.toggle('hidden', hidden); }
  function formFields(id) { return el(id).elements; }
  function dateKey(date = new Date()) {
    return [date.getFullYear(), date.getMonth() + 1, date.getDate()].map((n, i) => i ? String(n).padStart(2, '0') : n).join('-');
  }
  const validDay = day => /^\d{4}-\d\d-\d\d$/.test(day || '');
  function poster(url, kind, eager = false) {
    return `<div class="sy-poster"><span class="sy-poster-fallback" aria-hidden="true">${kind === 'tv' ? '▣' : '▤'}</span>
      ${syPosterImage(url,eager)}</div>`;
  }
  const posterPath = url => (url || '').match(/\/t\/p\/[^/]+(\/[A-Za-z0-9_-]+\.(?:jpg|jpeg|png|webp))$/)?.[1] || (/^\/[A-Za-z0-9_-]+\.(?:jpg|jpeg|png|webp)$/.test(url || '') ? url : '');
  const subPoster = path => path ? 'https://image.tmdb.org/t/p/w342' + path : '';
  const status = (name, yes) => '<span class="sy-badge' + (yes ? ' sy-ok' : '') + '">' + esc(name) + '</span>';
  const action = (type, index, label) => `<button type="button" class="sy-link" data-action="${type}" data-index="${index}">${label}</button>`;
  function dateText(at) {
    const d = new Date(typeof at === 'number' ? at * 1000 : at);
    return Number.isNaN(d.getTime()) ? '' : d.toLocaleString('zh-CN', { month:'numeric', day:'numeric', hour:'2-digit', minute:'2-digit', hour12:false });
  }
  async function copy(value) {
    if (window.isSecureContext && navigator.clipboard) {
      try { await navigator.clipboard.writeText(value); return; } catch {}
    }
    const input = document.createElement('textarea');
    input.value = value;
    input.style.cssText = 'position:fixed;left:-3000px;top:0';
    (document.querySelector('dialog[open]:modal') || document.body).append(input);
    input.select();
    const done = document.execCommand('copy');
    input.remove();
    if (!done) throw new Error('浏览器无法写入剪贴板');
  }
  async function config(force = false) {
    if (state.config && !force) return state.config;
    state.config = await api('/api/sy/settings');
    state.config.channels ||= [];
    state.config.rules ||= [];
    state.config.limits ||= {};
    return state.config;
  }
  async function saveConfig(delta) {
    const saved = await api('/api/sy/settings', { method:'PUT', body:JSON.stringify({ ...state.config, ...delta }) });
    state.config = { ...saved, channels:saved.channels || [], rules:saved.rules || [], limits:saved.limits || {} };
  }
  function channelOptions(select, provider, selected = Array.from(select.selectedOptions, option => option.value)) {
    const channels = state.config?.channels || [];
    const list = new Map(channels.filter(c => c.active && (!provider || c.provider === provider)).map(c => [c.id, c.name || c.id]));
    select.innerHTML = options([...list], select.multiple ? '' : '所有频道');
    for (const option of select.options) option.selected = selected.includes(option.value);
    if (!select.multiple && select.selectedIndex < 0) select.selectedIndex = 0;
  }

  function catalogGenres() {
    el('syCatalogGenre').innerHTML = options(genres[formFields('syCatalogForm').kind.value], '全部');
  }

  function renderDoubanPills() {
    const renderRow = (id, key, items, current) => {
      const box = el(id);
      if (!box) return;
      box.innerHTML = items.map(([val, label]) =>
        `<button type="button" class="sy-filter-pill" data-douban-key="${key}" data-douban-val="${esc(val)}" aria-pressed="${String(val === current)}">${esc(label)}</button>`
      ).join('');
    };
    const isBrowse = state.catalogMode === 'douban';
    const chartList = doubanCharts[state.doubanKind] || doubanCharts.movie;
    if (!chartList.some(([val]) => val === state.doubanChart)) state.doubanChart = 'realtime';
    renderRow('syDoubanKindPills', 'kind', [['movie','电影'],['tv','电视剧']], state.doubanKind);
    renderRow('syDoubanChartPills', 'chart', chartList, state.doubanChart);
    renderRow('syDoubanSortPills', isBrowse ? 'browseSort' : 'sort', isBrowse ? doubanBrowseSorts : doubanChartSorts, isBrowse ? state.doubanBrowseSort : state.doubanSort);
    renderRow('syDoubanYearPills', 'year', doubanYears, state.doubanYear);
    renderRow('syDoubanRegionPills', 'region', doubanRegions, state.doubanRegion);
    renderRow('syDoubanGenrePills', 'genre', doubanGenres, state.doubanGenre);
    renderRow('syDoubanStatusPills', 'status', doubanStatuses, state.doubanStatus);
    hide('syDoubanChartRow', isBrowse);
    hide('syDoubanYearRow', !isBrowse);
    hide('syDoubanMoreWrap', !state.doubanMoreOpen);
    const activeMore = [isBrowse ? state.doubanYear : '', state.doubanRegion, state.doubanGenre, state.doubanStatus].filter(Boolean).length;
    const toggle = el('syDoubanMoreToggle');
    if (toggle) {
      toggle.setAttribute('aria-expanded', String(state.doubanMoreOpen));
      toggle.textContent = state.doubanMoreOpen
        ? '收起筛选 ∧'
        : ('更多筛选' + (activeMore ? ` (${activeMore})` : '') + ' ∨');
    }
    const qInput = el('syDoubanQuery');
    if (qInput && qInput.value !== state.doubanKeyword) qInput.value = state.doubanKeyword;
  }

  function selectCatalogMode(mode) {
    state.catalogMode = mode;
    state.doubanKeyword = '';
    const fields = formFields('syCatalogForm');
    fields.q.value = mode.startsWith('douban') ? '' : state.catalogKeyword;
    const dq = el('syDoubanQuery');
    if (dq) dq.value = '';
    fields.list_id.value = mode === 'douban-lists' ? state.doubanList : state.catalogList;
    fields.list_id.setCustomValidity('');
    selectTab('syCatalogModes', mode);
    updateCatalogControls();
    loadCatalog();
  }

  function updateCatalogControls() {
    const mode = state.catalogMode;
    const browsing = mode === 'discover';
    const douban = mode.startsWith('douban');
    const doubanRich = mode === 'douban' || mode === 'douban-charts';
    const list = mode === 'lists' || mode === 'douban-lists';
    const searchable = browsing || (mode === 'douban-lists' && Boolean(state.doubanList));
    const fields = formFields('syCatalogForm');
    hide('syCatalogToolbar', doubanRich);
    hide('syDoubanControls', !doubanRich);
    hide('syCatalogKinds', douban || list);
    hide('syCatalogSort', !browsing || Boolean(state.catalogKeyword));
    hide('syCatalogSearch', !searchable);
    hide('syCatalogFilters', !browsing);
    hide('syCatalogChart', mode !== 'charts');
    hide('syCatalogList', !list);
    fields.q.disabled = !searchable;
    el('syCatalogSearch').querySelector('button').disabled = !searchable;
    fields.list_id.disabled = !list;
    el('syCatalogList').querySelector('button').disabled = !list;
    fields.q.placeholder = douban ? '在当前片单中找片' : '片名或 TMDB ID';
    fields.q.setAttribute('aria-label', fields.q.placeholder);
    fields.list_id.placeholder = douban ? '豆瓣公开片单链接或豆列编号' : 'TMDB 公开片单链接或编号';
    fields.list_id.setAttribute('aria-label', fields.list_id.placeholder);
    const count = ['language','year','genre','status'].filter(name => fields[name].value).length;
    text('syCatalogFilterCount', count ? ` · ${count} 项` : '');
    if (doubanRich) renderDoubanPills();
  }

  function catalogListID(value) {
    let id = value.trim();
    if (id.includes('/')) {
      try {
        const url = new URL(id);
        if (url.protocol !== 'https:' || !['www.themoviedb.org','themoviedb.org'].includes(url.host)) return '';
        id = url.pathname.match(/^\/list\/(\d+)(?:-[^/]+)?\/?$/)?.[1] || '';
      } catch { return ''; }
    }
    return /^\d{1,10}$/.test(id) && Number(id) > 0 && Number(id) <= 2147483647 ? String(Number(id)) : '';
  }

  const hoverIcons = {
    search: '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.1" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="11" cy="11" r="7"/><path d="m20 20-3.8-3.8"/></svg>',
    external: '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M14 5h5v5"/><path d="M10 14 19 5"/><path d="M19 13v5a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V7a2 2 0 0 1 2-2h5"/></svg>',
    share: '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><circle cx="18" cy="5" r="3"/><circle cx="6" cy="12" r="3"/><circle cx="18" cy="19" r="3"/><path d="m8.6 13.5 6.8 4M15.4 6.5l-6.8 4"/></svg>',
    bell: '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h18s-3-2-3-9"/><path d="M13.73 21a2 2 0 0 1-3.46 0"/></svg>',
    bellDone: '<svg width="15" height="15" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="M18 8A6 6 0 0 0 6 8c0 7-3 9-3 9h11"/><path d="m16 17 2 2 4-4"/><path d="M10.3 21a1.94 1.94 0 0 0 3.4 0"/></svg>',
  };

  function catalogCard(item, index) {
    const year = item.date?.slice(0,4) || '';
    const leftBadges = [
      kindName[item.kind] ? `<span class="sy-kind-pill">${esc(kindName[item.kind])}</span>` : '',
    ].filter(Boolean).join('');
    const rightBadges = [
      item.score > 0 ? `<span class="sy-score-pill" aria-label="评分 ${item.score.toFixed(1)}">${item.score.toFixed(1)}</span>` : '',
      item.in_library ? '<span class="sy-inlib-check" title="已入库" aria-label="已入库">✓</span>' : '',
    ].filter(Boolean).join('');
    const infoText = (item.overview || '').trim() || [year, kindName[item.kind]].filter(Boolean).join(' · ');
    const hasExt = Boolean(item.douban_id || item.id);
    const subTitle = item.subscribed_id ? '已订阅（点击查看订阅详情）' : '添加订阅';
    return `<article class="sy-poster-card" tabindex="0">
      <div class="sy-catalog-cover">${poster(item.poster,item.kind,index < 10)}
        <div class="sy-catalog-badges">
          <div class="sy-badges-left">${leftBadges}</div>
          <div class="sy-badges-right">${rightBadges}</div>
        </div>
        <div class="sy-cover-overlay">
          ${year ? `<div class="sy-hover-year">${esc(year)}</div>` : ''}
          <div class="sy-hover-title" title="${esc(item.title)}">${esc(item.title)}</div>
          ${infoText ? `<div class="sy-hover-info">${esc(infoText)}</div>` : ''}
          <div class="sy-hover-actions">
            <button type="button" class="sy-hover-icon" data-action="search" data-index="${index}" title="搜索资源" aria-label="搜索资源">${hoverIcons.search}</button>
            ${item.can_share ? `<button type="button" class="sy-hover-icon" data-action="share" data-index="${index}" title="分享已入库资源" aria-label="分享">${hoverIcons.share}</button>` : ''}
            ${hasExt ? `<button type="button" class="sy-hover-icon" data-action="external" data-index="${index}" title="${item.douban_id ? '打开豆瓣详情页' : '打开 TMDB 详情页'}" aria-label="打开详情页">${hoverIcons.external}</button>` : ''}
            <button type="button" class="sy-hover-icon${item.subscribed_id ? ' is-subscribed' : ''}" data-action="follow" data-index="${index}" title="${subTitle}" aria-label="${subTitle}">${item.subscribed_id ? hoverIcons.bellDone : hoverIcons.bell}</button>
          </div>
        </div>
      </div>
      <div class="sy-poster-meta"><strong title="${esc(item.title)}">${esc(item.title)}</strong>
        <small>${esc(year || kindName[item.kind] || '')}</small></div></article>`;
  }

  async function loadCatalog(page = 1) {
    const rev = ++state.catalogRev;
    const mode = state.catalogMode;
    const fields = formFields('syCatalogForm');
    const grid = el('syCatalogGrid');
    const append = page > 1;
    if (!append) {
      state.catalogPage = 1;
      state.catalog = [];
      grid.replaceChildren();
      hide('syCatalogPager', true);
      hide('syCatalogListTitle', true);
    }
    grid.setAttribute('aria-busy', 'false');
    text('syCatalogMessage','');
    const douban = mode.startsWith('douban');
    if (mode === 'douban-lists' && !state.doubanList) {
      text('syCatalogMessage', '粘贴豆瓣公开片单链接或填写豆列编号，即可在这里浏览影片。');
      return;
    }
    if (mode === 'lists' && !state.catalogList) {
      text('syCatalogMessage', '输入 TMDB 公开片单链接或编号，查看其中的电影和电视剧。');
      return;
    }

    const params = new URLSearchParams({ page });
    if (douban) {
      const view = { douban: 'browse', 'douban-charts': 'chart', 'douban-lists': 'list' }[mode];
      params.set('view',view);
      if (view === 'browse' || view === 'chart') {
        params.set('kind', state.doubanKind);
        if (view === 'browse') {
          if (state.doubanBrowseSort) params.set('sort', state.doubanBrowseSort);
          if (state.doubanYear) params.set('year', state.doubanYear);
        } else {
          params.set('chart', state.doubanChart);
          if (state.doubanSort) params.set('sort', state.doubanSort);
        }
        if (state.doubanRegion) params.set('region', state.doubanRegion);
        if (state.doubanGenre) params.set('genre', state.doubanGenre);
        if (state.doubanStatus) params.set('status', state.doubanStatus);
      }
      if (view === 'list') params.set('list',state.doubanList);
      if (state.doubanKeyword) params.set('q',state.doubanKeyword);
    } else if (mode === 'lists') {
      params.set('list_id', state.catalogList);
    } else {
      params.set('kind', fields.kind.value);
      if (mode === 'charts') {
        const chart = fields.chart.value;
        params.set(chart === 'day' || chart === 'week' ? 'trending' : 'chart', chart);
      } else {
        const keyword = state.catalogKeyword;
        if (keyword) params.set(/^\d+$/.test(keyword) ? 'id' : 'q', keyword);
        for (const name of ['sort','language','year','genre','status']) {
          if (fields[name].value) params.set(name,fields[name].value);
        }
      }
    }
    grid.setAttribute('aria-busy', 'true');
    el('syCatalogNext').disabled = true;
    text('syCatalogMessage',douban ? '正在加载豆瓣列表…' : '正在加载 TMDB…');
    try {
      const result = await api('/api/sy/catalog' + (douban ? '/douban?' : '?') + params);
      if (rev !== state.catalogRev) return;
      const key = item => item.douban_id ? 'douban:' + item.douban_id : item.kind + ':' + item.id;
      const seen = new Set(state.catalog.map(key));
      const cards = [];
      for (const item of result.items) {
        if (seen.has(key(item))) continue;
        seen.add(key(item));
        cards.push(catalogCard(item, state.catalog.length));
        state.catalog.push(item);
      }
      grid.insertAdjacentHTML('beforeend', cards.join(''));
      state.catalogPage = result.page;
      text('syCatalogListTitle', result.name || '');
      hide('syCatalogListTitle', !result.name);
      const more = result.page < result.pages;
      text('syCatalogMessage', result.message || (state.catalog.length ? '' : more ? '已查看的页面没有匹配影片，可继续加载。' : '没有匹配的影片'));
      hide('syCatalogPager', !more);
      text('syCatalogPage', `已显示 ${state.catalog.length} 部`);
    } catch (error) {
      if (rev !== state.catalogRev) return;
      text('syCatalogMessage', error.message);
      const needsKey = error.message.includes('TMDB API Key');
      const button = document.createElement('button');
      button.type='button'; button.className='sy-link'; button.textContent=needsKey ? '前往配置 ›' : '重试';
      button.onclick = needsKey ? () => { switchTab('core-config'); switchCoreSub('tmdb'); } : () => loadCatalog(page);
      el('syCatalogMessage').append('　',button);
    } finally {
      if (rev === state.catalogRev) {
        grid.setAttribute('aria-busy', 'false');
        el('syCatalogNext').disabled = false;
      }
    }
  }
  function parseResourceMeta(item) {
    const text = String(item.note || '');
    const low = text.toLowerCase();
    const isRemux = /\bremux\b|\bbdmv\b|原盘|蓝光原盘/i.test(text);
    let resRank = 0, resLabel = '', resKey = 'other';
    if (/(?:^|[^\d])(?:2160[pi]?|4k|uhd)(?:[^\da-z]|$)/i.test(text) || /4k|2160p/i.test(text)) {
      resRank = 4; resLabel = '4K'; resKey = '4k';
    } else if (/(?:^|[^\d])(?:1080[pi]?|fhd)(?:[^\da-z]|$)/i.test(text) || /1080p/i.test(text)) {
      resRank = 3; resLabel = '1080P'; resKey = '1080p';
    } else if (/(?:^|[^\d])720[pi]?(?:[^\da-z]|$)/i.test(text)) {
      resRank = 2; resLabel = '720P'; resKey = '720p';
    }

    let sizeBytes = Number(item.pt_size_bytes || 0);
    let sizeLabel = String(item.pt_size_text || '').trim();
    if (!sizeBytes) {
      const sm = text.match(/(\d+(?:\.\d+)?)\s*(TB|TiB|GB|GiB|MB|MiB)/i);
      if (sm) {
        const val = parseFloat(sm[1]);
        const unit = sm[2].toUpperCase();
        const mult = unit.startsWith('T') ? 1024 ** 4 : unit.startsWith('G') ? 1024 ** 3 : 1024 ** 2;
        if (!Number.isNaN(val) && val > 0) {
          sizeBytes = Math.round(val * mult);
          sizeLabel = `${sm[1]} ${unit.replace('IB', 'B')}`;
        }
      }
    }
    const sizeGB = sizeBytes > 0 ? sizeBytes / (1024 ** 3) : 0;

    let epCount = 0, epLabel = '', epComplete = false;
    let m;
    if ((m = text.match(/[全共]\s*(\d{1,4})\s*[集话話期]/))) {
      epCount = parseInt(m[1], 10) || 0;
      epComplete = true;
      epLabel = `全${epCount}集`;
    } else if ((m = text.match(/更(?:新)?[至到]\s*(?:第)?\s*(\d{1,4})\s*[集话話期]/))) {
      epCount = parseInt(m[1], 10) || 0;
      epLabel = `更至${epCount}集`;
    } else if ((m = text.match(/EP?\s*0?1\s*[-~～]\s*EP?\s*(\d{1,4})/i))) {
      epCount = parseInt(m[1], 10) || 0;
      epLabel = `E01-E${String(epCount).padStart(2, '0')}`;
    } else if ((m = text.match(/S(\d{1,2})\s*[-~～]\s*S(\d{1,2})/i))) {
      const s1 = parseInt(m[1], 10), s2 = parseInt(m[2], 10);
      epCount = Math.max(2, (s2 - s1 + 1) * 20);
      epComplete = true;
      epLabel = `S${String(s1).padStart(2, '0')}-S${String(s2).padStart(2, '0')}`;
    } else if (/全集|完结|全季|\bcomplete\b/i.test(text)) {
      epComplete = true;
      epCount = 500;
      epLabel = '全集';
    } else if ((m = text.match(/第\s*(\d{1,4})\s*[集话話期]/))) {
      epCount = parseInt(m[1], 10) || 1;
      epLabel = `第${epCount}集`;
    } else if ((m = text.match(/S\d{1,2}E(\d{1,3})/i))) {
      epCount = parseInt(m[1], 10) || 1;
      epLabel = `E${m[1]}`;
    }
    const epKey = epComplete ? 'complete' : (epCount > 1 ? 'multi' : 'single');

    const hasDV = /dolby[\s.-]?vision|\bdovi\b|\bdv\b|杜比视界|杜比/i.test(text);
    const hasHDR = /\bhdr10\+?\b|\bhdr\b|\bhlg\b/i.test(text);
    const has60fps = /60\s*fps|60帧|高帧|高码|hq/i.test(text);
    const hasZhSub = /中字|中英|双语|简繁|简体|繁体|国语|国粤|特效字幕|\bchs\b|\bcht\b/i.test(text);
    const isFree = !item.slug || Boolean(item.unlocked) || !(item.unlock_points > 0);
    const ts = item.datetime ? (Date.parse(item.datetime) || 0) : 0;

    return {
      isRemux, resRank, resLabel, resKey,
      sizeBytes, sizeGB, sizeLabel,
      epCount, epLabel, epComplete, epKey,
      hasDV, hasHDR, has60fps, hasZhSub, isFree, ts, low,
    };
  }

  function renderResources(root, items, media, subscription, group='all', filters=null) {
    const prev = state.resources.get(root);
    const f = filters || prev?.filters || { sort: 'smart', res: '', feat: '', size: '', ep: '' };
    state.resources.set(root, { items, media, subscription, group, filters: f });
    const channels = new Map((state.config?.channels || []).map(channel =>
      [channel.provider+':'+channel.id.toLowerCase(), channel.name || '@'+channel.id]));

    let channelCount = 0;
    let ptCount = 0;
    const enriched = [];

    items.forEach((item, index) => {
      const source = item.source || '';
      const isPT = item.provider === 'pt' || source.startsWith('pt:');
      const id = source.replace(/^tg:|^@/i,'').replace(/^@/,'').trim();
      const name = channels.get(item.provider+':'+id.toLowerCase());
      const fromChannel = !isPT && (!!name || /^(tg:|@)/i.test(source));
      if (isPT) ptCount++;
      if (fromChannel) channelCount++;

      if (group === 'pt' && !isPT) return;
      if (group === 'channel' && !fromChannel) return;
      if (group === 'service' && (fromChannel || isPT)) return;

      const meta = parseResourceMeta(item);
      const ptSiteLabel = item.pt_site_name || source.replace(/^pt:/,'') || 'PT 站点';
      const srcTag = isPT ? ['PT · ' + ptSiteLabel, 'is-green']
        : (fromChannel ? [name || (id ? '@'+id : '频道'), 'is-muted'] : ['搜索服务', 'is-muted']);

      enriched.push({ item, index, meta, isPT, ptSiteLabel, srcTag });
    });

    const totalInGroup = enriched.length;

    // Apply attribute filters
    const filtered = enriched.filter(({ meta }) => {
      if (f.res === 'remux' && !meta.isRemux) return false;
      if (f.res && f.res !== 'remux' && meta.resKey !== f.res) return false;
      if (f.feat === 'dv' && !meta.hasDV) return false;
      if (f.feat === 'hdr' && !meta.hasHDR) return false;
      if (f.feat === '60fps' && !meta.has60fps) return false;
      if (f.feat === 'zhsub' && !meta.hasZhSub) return false;
      if (f.feat === 'free' && !meta.isFree) return false;
      if (f.size === 'xl' && meta.sizeGB < 20) return false;
      if (f.size === 'lg' && (meta.sizeGB < 5 || meta.sizeGB >= 20)) return false;
      if (f.size === 'md' && (meta.sizeGB < 1 || meta.sizeGB >= 5)) return false;
      if (f.size === 'sm' && (meta.sizeGB <= 0 || meta.sizeGB >= 1)) return false;
      if (f.ep && meta.epKey !== f.ep) return false;
      return true;
    });

    // Apply sorting
    filtered.sort((a, b) => {
      const ma = a.meta, mb = b.meta;
      switch (f.sort) {
        case 'res_desc':
          if (mb.resRank !== ma.resRank) return mb.resRank - ma.resRank;
          if (mb.isRemux !== ma.isRemux) return mb.isRemux ? 1 : -1;
          return mb.sizeBytes - ma.sizeBytes;
        case 'size_desc':
          return mb.sizeBytes - ma.sizeBytes;
        case 'size_asc':
          if (ma.sizeBytes === 0 && mb.sizeBytes > 0) return 1;
          if (mb.sizeBytes === 0 && ma.sizeBytes > 0) return -1;
          return ma.sizeBytes - mb.sizeBytes;
        case 'ep_desc':
          if (mb.epComplete !== ma.epComplete) return mb.epComplete ? 1 : -1;
          if (mb.epCount !== ma.epCount) return mb.epCount - ma.epCount;
          return mb.resRank - ma.resRank;
        case 'time_desc':
          return mb.ts - ma.ts;
        case 'smart':
        default: {
          // 综合推荐：清晰度 > 全集/集数 > 杜比/HDR/原盘 > 体积 > 免积分
          if (mb.resRank !== ma.resRank) return mb.resRank - ma.resRank;
          if (mb.epComplete !== ma.epComplete) return mb.epComplete ? 1 : -1;
          if (mb.epCount !== ma.epCount) return mb.epCount - ma.epCount;
          const qa = (ma.isRemux ? 2 : 0) + (ma.hasDV ? 2 : 0) + (ma.hasHDR ? 1 : 0) + (ma.hasZhSub ? 1 : 0);
          const qb = (mb.isRemux ? 2 : 0) + (mb.hasDV ? 2 : 0) + (mb.hasHDR ? 1 : 0) + (mb.hasZhSub ? 1 : 0);
          if (qb !== qa) return qb - qa;
          if (mb.sizeBytes !== ma.sizeBytes) return mb.sizeBytes - ma.sizeBytes;
          if (mb.isFree !== ma.isFree) return mb.isFree ? 1 : -1;
          return a.index - b.index;
        }
      }
    });

    const cards = filtered.map(({ item, index, meta, isPT, ptSiteLabel, srcTag }) => {
      const title = item.note?.split('\n').find(Boolean) || media.title || '网盘资源';
      const image = media.poster || item.images?.[0];
      const unlockLabel = item.slug && !item.unlocked ? (item.unlock_points > 0 ? `需 ${item.unlock_points} 积分` : '免费解锁') : '';
      const chips = [
        `<span class="sy-res-tag ${srcTag[1]}">${esc(srcTag[0])}</span>`,
        (!isPT && providerName[item.provider]) ? status(providerName[item.provider], false) : '',
        meta.resLabel ? `<span class="sy-res-tag is-res">${esc(meta.resLabel)}</span>` : '',
        meta.isRemux ? `<span class="sy-res-tag is-purple">Remux</span>` : '',
        meta.hasDV ? `<span class="sy-res-tag is-purple">杜比</span>` : '',
        meta.hasHDR ? `<span class="sy-res-tag is-amber">HDR</span>` : '',
        meta.epLabel ? `<span class="sy-res-tag is-green">${esc(meta.epLabel)}</span>` : '',
        meta.sizeLabel ? `<span class="sy-res-tag is-size">${esc(meta.sizeLabel)}</span>` : '',
        (isPT && item.pt_promo) ? status(item.pt_promo, true) : '',
        (isPT && item.pt_seeders) ? status('↑' + item.pt_seeders, false) : '',
        unlockLabel ? `<span class="sy-res-tag is-amber">${esc(unlockLabel)}</span>` : '',
      ].filter(Boolean).join('');

      const actionBtns = isPT
        ? `${item.pt_details_url ? `<a class="sy-pill-btn sy-pill-ghost" style="text-decoration:none;" href="${esc(item.pt_details_url)}" target="_blank" rel="noopener">详情</a>` : ''}
           <button type="button" class="sy-pill-btn sy-pill-primary" data-action="push-qb" data-index="${index}">⬇️ 推送 qB 下载</button>`
        : `<button type="button" class="sy-pill-btn sy-pill-ghost" data-action="copy" data-index="${index}">复制</button>
           <button type="button" class="sy-pill-btn sy-pill-primary" data-action="follow" data-index="${index}">订阅</button>
           <button type="button" class="sy-pill-btn sy-pill-primary" data-action="transfer" data-index="${index}">${item.slug && !item.unlocked ? '解锁并转存' : '转存'}</button>`;

      return `<article class="sy-resource-card">${image ? poster(image, media.kind) : ''}
        <div class="sy-resource-body">
          <div class="sy-resource-meta">${chips}${item.datetime ? '<time class="sy-note">'+esc(dateText(item.datetime))+'</time>' : ''}</div>
          <strong class="sy-result-name" title="${esc(title)}">${esc(title)}</strong>
          ${item.note ? '<details class="sy-resource-note"><summary>查看详情</summary><div>'+esc(item.note)+'</div></details>' : ''}
          <div class="sy-card-actions sy-resource-actions">${actionBtns}</div>
        </div></article>`;
    });

    const counts = [['all','全部',items.length]];
    if (ptCount > 0) counts.push(['pt','PT 站点',ptCount]);
    counts.push(['channel','频道',channelCount],['service','搜索服务',Math.max(0, items.length-channelCount-ptCount)]);

    const hasActiveFilter = Boolean(f.res || f.feat || f.size || f.ep || (f.sort && f.sort !== 'smart'));
    const selOpt = (val, cur, label) => `<option value="${val}"${val===cur?' selected':''}>${label}</option>`;
    const toolbar = items.length ? `<div class="sy-res-toolbar" role="region" aria-label="排序与筛选">
      <div class="sy-res-filters">
        <select class="sy-res-select" data-res-filter="sort" aria-label="排序规则">
          ${selOpt('smart', f.sort, '✨ 综合推荐')}
          ${selOpt('res_desc', f.sort, '📺 清晰度优先')}
          ${selOpt('size_desc', f.sort, '💾 体积从大到小')}
          ${selOpt('size_asc', f.sort, '💾 体积从小到大')}
          ${selOpt('ep_desc', f.sort, '📚 集数/全集优先')}
          ${selOpt('time_desc', f.sort, '🕒 最新发布')}
        </select>
        <select class="sy-res-select" data-res-filter="res" aria-label="清晰度筛选">
          ${selOpt('', f.res, '全部清晰度')}
          ${selOpt('4k', f.res, '4K / 2160P')}
          ${selOpt('1080p', f.res, '1080P')}
          ${selOpt('720p', f.res, '720P')}
          ${selOpt('remux', f.res, '原盘 / Remux')}
          ${selOpt('other', f.res, '其他清晰度')}
        </select>
        <select class="sy-res-select" data-res-filter="size" aria-label="资源大小筛选">
          ${selOpt('', f.size, '全部大小')}
          ${selOpt('xl', f.size, '≥ 20 GB')}
          ${selOpt('lg', f.size, '5 ~ 20 GB')}
          ${selOpt('md', f.size, '1 ~ 5 GB')}
          ${selOpt('sm', f.size, '< 1 GB')}
        </select>
        <select class="sy-res-select" data-res-filter="ep" aria-label="集数筛选">
          ${selOpt('', f.ep, '全部集数')}
          ${selOpt('complete', f.ep, '全集 / 完结')}
          ${selOpt('multi', f.ep, '更新中 / 多集')}
          ${selOpt('single', f.ep, '单集 / 电影')}
        </select>
        <select class="sy-res-select" data-res-filter="feat" aria-label="画质与特征筛选">
          ${selOpt('', f.feat, '全部特征')}
          ${selOpt('dv', f.feat, '杜比视界 (DV)')}
          ${selOpt('hdr', f.feat, 'HDR')}
          ${selOpt('zhsub', f.feat, '中字 / 国语')}
          ${selOpt('60fps', f.feat, '高帧 / 高码')}
          ${selOpt('free', f.feat, '免积分 / 已解锁')}
        </select>
        ${hasActiveFilter ? '<button type="button" class="sy-res-reset" data-action="reset-filters">重置</button>' : ''}
      </div>
      <span class="sy-res-count">显示 <b>${filtered.length}</b> / ${totalInGroup} 项</span>
    </div>` : '';

    root.innerHTML = '<div class="sy-segment" role="group" aria-label="资源来源">' +
      counts.map(([key,label,count]) => `<button type="button" data-group="${key}" aria-pressed="${key===group}">${label} (${count})</button>`).join('') +
      '</div>' + toolbar +
      (cards.length ? `<div class="sy-resource-list" style="margin-top:12px;">${cards.join('')}</div>`
        : '<p class="sy-media-message">暂无符合当前筛选条件的资源</p>');
  }

  function resourceFilterChange(event) {
    const sel = event.target.closest('select[data-res-filter]');
    const cache = state.resources.get(event.currentTarget);
    if (!sel || !cache) return;
    const nextFilters = { ...cache.filters, [sel.dataset.resFilter]: sel.value };
    renderResources(event.currentTarget, cache.items, cache.media, cache.subscription, cache.group || 'all', nextFilters);
  }
  async function getResources(root, params, media, subscription=0, defaultGroup='all') {
    const request = {};
    state.requests.set(root,request);
    state.resources.delete(root);
    root.textContent='正在搜索资源…';
    try {
      const items = subscription ? await api('/api/sy/subscriptions/'+subscription+'/search',{method:'POST'}) : await api('/api/sy/resources?'+params);
      if (state.requests.get(root) === request) {
        renderResources(root,items,media,subscription,defaultGroup);
        if (root.id === 'sySearchOutput') text('sySearchTime','最近查询 '+dateText(Date.now()/1000));
      }
      if (subscription && state.page === 'sy-subscriptions') loadSubscriptions();
    } catch(error) {
      if (state.requests.get(root) !== request) return;
      root.textContent=error.message;
      if (error.message.includes('PanSou')) {
        const button = document.createElement('button');
        button.type='button'; button.className='sy-link'; button.textContent='打开订阅配置 ›';
        button.onclick=()=>{ close('syDetailDialog'); state.subsTab='config'; switchTab('sy-subscriptions'); };
        root.append('　',button);
      }
    }
  }
  function detailSearch(media, subscription=0) {
    state.detail = {media,subscription};
    const fields = formFields('syDetailForm');
    fields.q.value=media.title;
    fields.provider.value=media.provider || '115';
    fields.q.disabled=fields.provider.disabled=Boolean(subscription);
    el('syDetailMedia').innerHTML=`<div class="sy-detail-hero">${poster(media.poster,media.kind)}<div><strong>${esc(media.title)}</strong>
      <p>${esc([kindName[media.kind],media.date?.slice(0,4)].filter(Boolean).join(' · '))}</p>
      ${media.overview ? '<p>'+esc(media.overview)+'</p>' : ''}</div></div>`;
    open('syDetailDialog');
    const detailParams = new URLSearchParams(new FormData(el('syDetailForm')));
    detailParams.set('skip_pt', '1');
    if (media?.tmdb_id) detailParams.set('tmdb_id', String(media.tmdb_id));
    if (media?.kind) detailParams.set('kind', media.kind);
    getResources(el('syDetailOutput'), detailParams, media, subscription);
  }
  async function ensureResourceUnlocked(resource) {
    return Boolean(resource?.url);
  }
  async function resourceAction(event) {
    const button=event.target.closest('button');
    const cache=state.resources.get(event.currentTarget);
    if (!button || !cache) return;
    const {items,media,subscription,group,filters}=cache;
    if (button.dataset.group) return renderResources(event.currentTarget,items,media,subscription,button.dataset.group,filters);
    if (button.dataset.action==='reset-filters') return renderResources(event.currentTarget,items,media,subscription,group||'all',{ sort:'smart', res:'', feat:'', size:'', ep:'' });
    const resource=items[Number(button.dataset.index)];
    if (!resource) return;
    try {
      if (button.dataset.action==='copy') {
        if (resource.slug && !resource.unlocked) {
          await ensureResourceUnlocked(resource);
        }
        if (!resource.url) {
          throw new Error('该资源尚未获取到直链，请先解锁或配置对应站点凭证');
        }
        await copy(resource.url+(resource.password?'\n提取码：'+resource.password:''));
        toast('资源链接已复制');
      } else if (button.dataset.action==='open') {
        if (/^https?:\/\//i.test(resource.url || '')) window.open(resource.url, '_blank', 'noopener');
      } else if (button.dataset.action==='follow') {
        close('syDetailDialog');
        const sub=state.subs.find(item=>item.id===subscription);
        const isCloudShare = /^https?:\/\/(?:[^/]+\.)?(?:115\.com|115cdn\.com|anxia\.com|123pan\.com|123684\.com|123865\.com|aliyundrive\.com|alipan\.com|quark\.cn|cloud\.189\.cn|gyg\.la|guangya\.cn)\//i.test(resource.url || '');
        const isOfflineLink = /^(?:ed2k:\/\/|magnet:\?)/i.test(resource.url || '');
        const cleanTitle = media?.title || (resource.note?.split('\n').find(Boolean) || '').replace(/^\[[^\]]+\][：:\s]*/,'').replace(/\s*\(\d{4}\).*$/,'').trim();
        const chId = (resource.source || '').replace(/^tg:|^@/i,'').trim();
        const detail = { provider: isOfflineLink ? '115' : (resource.provider || '115') };
        if (isCloudShare) {
          const url = new URL(resource.url);
          if (resource.password && resource.provider==='115' && !url.searchParams.has('password')) url.searchParams.set('password',resource.password);
          detail.source_url = url.href;
        } else if (isOfflineLink) {
          detail.source_url = resource.url;
        } else if (chId && chId !== 'ext' && chId !== 'ext' && chId !== 'ext:pansou' && chId !== 'ext' && chId !== 'ext') {
          detail.channel_ids = [chId];
        }
        await openFollow(sub ? {...sub,details:{...sub.details,...detail}} : {...media, title: cleanTitle, ...detail});
      } else if (button.dataset.action==='push-qb') {
        button.disabled = true;
        const origText = button.textContent;
        button.textContent = '推送中…';
        try {
          const title = resource.note?.split('\n').find(Boolean) || media?.title || 'PT 资源';
          await api('/api/pt/downloads', {
            method: 'POST',
            body: JSON.stringify({
              site_id: resource.pt_site_id || 0,
              site_name: resource.pt_site_name || (resource.source || '').replace(/^pt:/, ''),
              title,
              download_url: resource.url || '',
              size_bytes: resource.pt_size_bytes || 0,
            }),
          });
          button.textContent = '已推 qB ✓';
          toast('已推送至 qBittorrent，下载完成后将自动上传 115 并整理入库');
        } catch (err) {
          button.disabled = false;
          button.textContent = origText;
          throw err;
        }
      } else if (button.dataset.action==='transfer') {
        if (resource.slug && !resource.unlocked) {
          await ensureResourceUnlocked(resource);
        }
        close('syDetailDialog');
        await openTransferModal(resource.url || '', resource.password || '', subscription);
      }
    } catch(error) { toast(error.message); }
  }
  async function openTransferModal(rawUrl='', rawPwd='', subscription=0) {
    state.transfer=subscription;
    const fields=formFields('syTransferForm');
    const isDirect115 = /^https?:\/\/(?:[^/]+\.)?(?:115\.com|115cdn\.com|anxia\.com)\/s\//i.test(rawUrl);
    const isOffline = /^(?:ed2k:\/\/|magnet:\?)/i.test(rawUrl);
    const hint = el('syTransferPostHint');
    if (!rawUrl || isDirect115 || isOffline) {
      fields.url.value = rawUrl;
      fields.password.value = rawPwd || '';
      hint.innerHTML = '';
      hide('syTransferPostHint', true);
    } else {
      fields.url.value = '';
      fields.password.value = '';
      hint.innerHTML = '该频道原帖未直接附带 115 直链，可先 <a class="sy-link" href="' + esc(rawUrl || '#') + '" target="_blank" rel="noopener">打开原帖获取链接</a> 后粘贴到下方转存：';
      hide('syTransferPostHint', false);
    }
    hide('syTransferPicker', true);
    text('syTransferCustomHint', '');
    text('syTorrentStatus', '支持直接导入本地 .torrent 种子文件自动转磁力');
    if (el('syTorrentFile')) el('syTorrentFile').value = '';
    resetTransfer();
    issue('syTransferOutput','');
    await loadTransferTargets(isOffline);
    open('syTransferDialog');
  }
  function selectPreferredTransferTarget(preferOffline) {
    const box = el('syTransferTargetList');
    if (!box) return;
    if (preferOffline) {
      const offRadio = box.querySelector('input[name="target_cid"][data-offline-default="true"]');
      if (offRadio) { offRadio.checked = true; return; }
    }
    const first = box.querySelector('input[name="target_cid"]');
    if (first && !box.querySelector('input[name="target_cid"]:checked')) first.checked = true;
  }
  async function loadTransferTargets(preferOffline=false) {
    const box = el('syTransferTargetList');
    if (!box) return;
    box.innerHTML = '<span class="sy-note">正在读取转存目录…</span>';
    try {
      const targets = await api('/api/sy/transfer/targets');
      if (!targets?.length) {
        box.innerHTML = '<span class="sy-note">未配置快捷目录，可点击下方「浏览其他 115 目录…」自由选择</span>';
        return;
      }
      const offIdx = preferOffline ? targets.findIndex(t => t.offline_default) : -1;
      const defIdx = offIdx >= 0 ? offIdx : 0;
      box.innerHTML = targets.map((t, idx) =>
        `<label class="sy-target-radio"><input type="radio" name="target_cid" value="${esc(t.cid)}" ${t.offline_default?'data-offline-default="true"':''} ${idx===defIdx?'checked':''}/><span><strong>${esc(t.label)}</strong>${t.path ? ' <small class="sy-note">'+esc(t.path)+'</small>' : ''}</span></label>`
      ).join('');
    } catch {
      box.innerHTML = '';
    }
  }
  function setTransferCustomTarget(cid, path) {
    const box = el('syTransferTargetList');
    if (!box || !cid) return;
    let existing = box.querySelector(`input[name="target_cid"][value="${CSS.escape(cid)}"]`);
    if (existing) {
      existing.checked = true;
      return;
    }
    const prev = box.querySelector('[data-custom-target="true"]');
    if (prev) prev.remove();
    box.insertAdjacentHTML('beforeend',
      `<label class="sy-target-radio" data-custom-target="true"><input type="radio" name="target_cid" value="${esc(cid)}" checked/><span><strong>自定义 115 目录</strong> <small class="sy-note">${esc(path || ('CID ' + cid))}</small></span></label>`);
    text('syTransferCustomHint', '已选自定义目录：' + (path || cid));
  }
  async function handleTorrentFilePick(event) {
    const file = event.target.files?.[0];
    if (!file) return;
    text('syTorrentStatus', '正在解析种子文件…');
    issue('syTransferOutput', '');
    try {
      const fd = new FormData();
      fd.append('file', file);
      const res = await fetch('/api/sy/transfer/torrent', {
        method: 'POST',
        headers: token ? { Authorization: 'Bearer ' + token } : {},
        body: fd,
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) throw new Error(data.error || ('HTTP ' + res.status));
      const fields = formFields('syTransferForm');
      fields.url.value = data.magnet || '';
      fields.password.value = '';
      resetTransfer();
      selectPreferredTransferTarget(true);
      text('syTorrentStatus', '已解析种子：' + (data.name || data.info_hash));
      toast('种子已解析为磁力链接，选择目录后点确认转存');
    } catch (error) {
      text('syTorrentStatus', '种子解析失败：' + error.message);
      issue('syTransferOutput', error.message);
    } finally {
      event.target.value = '';
    }
  }
  function resetTransfer() {
    el('syTransferFiles').replaceChildren();
    hide('syTransferFilesLabel',true);
    text('syTransferAction','确认转存');
  }
  async function transfer(event) {
    event.preventDefault();
    const button=el('syTransferAction');
    const form=event.currentTarget;
    const raw=dataOf(form);
    const chosenTarget = form.querySelector('input[name="target_cid"]:checked')?.value || '';
    const input={...raw, target_cid: chosenTarget, subscription_id:state.transfer, quick_save: !raw.file_id};
    button.disabled=true;
    issue('syTransferOutput','');
    try {
      const result=await api('/api/sy/transfer',{method:'POST',body:JSON.stringify(input)});
      if (result.status==='saved') {
        close('syTransferDialog');
        const msg = result.mode==='offline'
          ? '已提交到 115 离线下载'
          : result.auto_action==='organize'
            ? '115 转存成功，已触发后台自动整理并生成 STRM'
            : result.auto_action==='sync'
              ? '115 转存成功，已触发后台同步生成 STRM'
              : '115 转存成功';
        toast(msg);
      } else if (result?.length) {
        el('syTransferFiles').innerHTML=options(result.map(item=>[item.file_id,(item.is_dir?'目录 · ':'')+item.name]));
        hide('syTransferFilesLabel',false);
        text('syTransferAction','确认转存');
      } else issue('syTransferOutput','这个分享没有可转存的文件');
    } catch(error) { issue('syTransferOutput',error.message); }
    finally { button.disabled=false; }
  }
  const channelKey = item => item.provider+':'+item.id.toLowerCase();
  function renderChannels() {
    const active = state.searchTab === 'channels';
    text('syChannelHeading', active ? 'Telegram 频道' : 'Telegram 频道库');
    text('syChannelHelp', active ? '已启用的频道会出现在搜索筛选里。' : '从频道库启用后，频道即可参与搜索。');
    el('syChannelGroups').innerHTML = providers.map(([provider,label]) => {
      const rows=state.config.channels.filter(item=>item.provider===provider && item.active===active);
      return `<section class="sy-provider-group"><header><h3>${label} <span class="sy-note">${rows.length} 个频道</span></h3><button type="button" class="sy-button" data-add="${provider}">添加频道</button></header>
        ${rows.length ? '<ul class="sy-channel-grid">'+rows.map(item=>`<li class="sy-channel-card">
        <dl><dt>频道名称</dt><dd>${esc(item.name || '@'+item.id)}</dd><dt>频道 ID</dt><dd>@${esc(item.id)}</dd></dl>
        <span class="sy-card-actions"><button type="button" class="sy-link" data-key="${esc(channelKey(item))}" data-do="edit">编辑</button>
        <button type="button" class="sy-link" data-key="${esc(channelKey(item))}" data-do="move">${active?'移入频道库':'启用'}</button>
        <button type="button" class="sy-link" data-key="${esc(channelKey(item))}" data-do="delete">移除</button></span></li>`).join('')+'</ul>' : ''}</section>`;
    }).join('');
  }
  function runSearchForm(refresh=false) {
    const form = el('sySearchForm');
    const params = new URLSearchParams(new FormData(form));
    params.set('skip_pt', '1');
    if (refresh) params.set('refresh', 'true');
    getResources(el('sySearchOutput'), params, {title: params.get('q') || ''});
  }
  async function selectSearch(tab) {
    state.searchTab=tab;
    selectTab('sySearchTabs',tab);
    hide('sySearchPane',tab!=='search');
    hide('syChannelPane',tab==='search');
    try {
      await config(true);
      if (state.searchTab!==tab) return;
      if (tab==='search') {
        channelOptions(el('sySearchChannel'),el('sySearchProvider').value);
        if ((state.config?.channels || []).some(c => c.active)) {
          runSearchForm(false);
        }
      }
      else renderChannels();
    } catch(error) { toast(error.message); }
  }
  function editChannel(item={}) {
    state.channel=item.id ? channelKey(item) : null;
    const form=formFields('syChannelForm');
    form.id.value=item.id || '';
    form.name.value=item.name || '';
    form.provider.value=item.provider || '115';
    issue('syChannelError','');
    open('syEditChannelDialog');
  }
  async function channelAction(event) {
    const button=event.target.closest('button');
    if (!button) return;
    if (button.dataset.add) return editChannel({provider:button.dataset.add});
    const item=state.config.channels.find(c=>channelKey(c)===button.dataset.key);
    if (!item) return;
    if (button.dataset.do==='edit') return editChannel(item);
    const remove=button.dataset.do==='delete';
    if (remove && !confirm('从 SkyStrm 移除这个频道？')) return;
    const channels=remove ? state.config.channels.filter(c=>c!==item) :
      state.config.channels.map(c=>c===item ? {...c,active:!c.active} : c);
    try { await saveConfig({channels}); renderChannels(); } catch(error) { toast(error.message); }
  }
  async function saveChannel(event) {
    event.preventDefault();
    const channel=dataOf(event.currentTarget);
    channel.id=channel.id.trim().replace(/^@/,'');
    channel.active=state.searchTab==='channels';
    const channels=state.config.channels.filter(item=>channelKey(item)!==state.channel);
    try { await saveConfig({channels:[...channels,channel]}); close('syEditChannelDialog'); renderChannels(); }
    catch(error) { issue('syChannelError',error.message); }
  }
  async function importChannels(event) {
    const file=event.target.files[0];
    event.target.value='';
    if (!file) return;
    try {
      if (file.size>65536) throw new Error('频道配置文件过大');
      const contents=JSON.parse(await file.text());
      const input=Array.isArray(contents) ? contents : contents.channels;
      if (!Array.isArray(input) || !input.length) throw new Error('文件没有频道数据');
      const channels=new Map(state.config.channels.map(c=>[channelKey(c),c]));
      for (const item of input) {
        const channel={id:String(item.id||'').trim().replace(/^@/,''),name:String(item.name||''),provider:String(item.provider||'115'),active:state.searchTab==='channels'};
        channels.set(channelKey(channel),channel);
      }
      await saveConfig({channels:[...channels.values()]});
      renderChannels();
      toast('频道已导入');
    } catch(error) { toast(error.message); }
  }
  function exportChannels() {
    if (!state.config) return;
    const channels=state.config.channels.filter(c=>c.active===(state.searchTab==='channels'));
    const url=URL.createObjectURL(new Blob([JSON.stringify({channels},null,2)],{type:'application/json'}));
    const a=document.createElement('a');
    a.href=url; a.download=state.searchTab==='channels'?'skystrm-channels.json':'skystrm-channel-library.json';
    a.click();
    setTimeout(()=>URL.revokeObjectURL(url),1000);
  }

  function renderSubscriptions() {
    const f=dataOf(el('sySubsFilter'));
    const cutoff=new Date();
    cutoff.setHours(0,0,0,0);
    if (f.since) cutoff.setDate(cutoff.getDate()-Number(f.since)+1);
    const items=state.subs.filter(item=>item.kind===state.subsTab && (!f.q || item.title.toLowerCase().includes(f.q.trim().toLowerCase())) &&
      (!f.status || (f.status==='done')===item.in_library) && (!f.provider || f.provider===item.details.provider) &&
      (!f.since || Math.max(item.updated_at || 0,item.checked_at || 0)*1000>=cutoff.getTime()));
    text('sySubsMessage',items.length?'共 '+items.length+' 项订阅':'没有符合条件的订阅');
    el('sySubsList').innerHTML=items.map(item=>`<article class="sy-subscription-card">
      <div class="sy-sub-cover">${poster(subPoster(item.details.poster),item.kind)}
        <div class="sy-sub-badges">${status(item.in_library?(item.details.season?'已有入库':'已入库'):'待入库',item.in_library)}
        ${item.details.season ? status('第 '+item.details.season+' 季',false) : ''}</div>
      </div>
      <div class="sy-sub-content"><strong class="sy-result-name" title="${esc(item.title)}">${esc(item.title)}</strong>
        <p class="sy-note">${esc([providerName[item.details.provider],item.episode,item.day].filter(Boolean).join(' · '))}</p>
        ${item.checked_at ? '<p class="sy-note">搜索 '+esc(dateText(item.checked_at))+' · '+item.matches+' 项</p>' : ''}
        <div class="sy-card-actions">${action('search',item.id,'搜索')}${action('progress',item.id,'入库进度')}${item.can_share?action('share',item.id,'分享'):''}</div>
        <details class="sy-sub-menu"><summary>更多操作</summary><div class="sy-card-actions">
          ${item.details.season?action('schedule',item.id,'刷新排期'):''}
          ${item.details.season&&item.details.provider==='115'?action('season-pack',item.id,'整季补集'):''}
          ${action('edit',item.id,'编辑')}${action('delete',item.id,'删除')}
        </div></details>
      </div></article>`).join('');
  }
  async function loadSubscriptions() {
    const rev=++state.subsRev;
    text('sySubsMessage','正在读取订阅…');
    try {
      const items=await api('/api/sy/subscriptions');
      if(rev===state.subsRev) { state.subs=items; renderSubscriptions(); }
      return items;
    } catch(error) {
      if(rev===state.subsRev) text('sySubsMessage',error.message);
      return [];
    }
  }
  async function selectSubs(tab) {
    state.subsTab=tab;
    const isConfig = tab === 'config';
    selectTab('sySubsTabs',tab);
    hide('sySubsTabs', isConfig);
    hide('sySubsHeading', isConfig);
    if (el('sySubsTitle')) text('sySubsTitle', isConfig ? '资源与订阅配置' : '影视订阅');
    for(const button of document.querySelectorAll('#syGroupSub [data-tab="sy-subscriptions"]')) {
      const isCfgBtn = button.dataset.sySubtab === 'config';
      const active = isConfig ? isCfgBtn : !isCfgBtn;
      button.classList.toggle('active', active);
      if (active) button.setAttribute('aria-current','page');
      else button.removeAttribute('aria-current');
    }
    const label=isConfig ? '配置' : el('sySubsTabs').querySelector('[aria-pressed="true"]')?.textContent;
    if(label) text('breadcrumb','资源管理 / '+label);
    const list=tab==='movie'||tab==='tv';
    for (const [id,visible] of [['sySubsPane',list],['syStandaloneCalendar',tab==='calendar'],['syRulesPane',tab==='rules'],['sySettingsForm',isConfig]]) hide(id,!visible);
    window.syDashboard.setCalendarHost(tab==='calendar');
    try {
      if (list) await loadSubscriptions();
      else if (tab==='rules'||tab==='config') {
        await config(true);
        if (tab==='rules') await loadPTSitesForStrategy();
        if (tab!==state.subsTab) return;
        if (tab==='rules') { renderStrategy(); renderRules(); }
        else renderSettings();
      }
    } catch(error) { toast(error.message); }
  }
  function updateFollowEpisodeFields() {
    const fields=formFields('syFollowForm');
    const isTV=fields.kind.value==='tv';
    hide('syFollowSeason',!isTV);
    hide('syFollowEpisode',!isTV || Boolean(fields.season.value));
  }
  async function openFollow(item={}) {
    await config();
    const details=item.details || item;
    state.follow={ id:item.details ? item.id : 0, poster:item.details?.poster || posterPath(item.poster) };
    const form=el('syFollowForm');
    form.reset();
    const f=form.elements;
    f.title.value=item.title || '';
    f.tmdb_id.value=details.tmdb_id || '';
    f.kind.value=item.kind || (state.subsTab==='tv'?'tv':'movie');
    const today = dateKey();
    f.day.value=validDay(item.day) ? item.day : (validDay(item.schedule_day) && item.schedule_day >= today ? item.schedule_day : today);
    f.episode.value=item.episode || item.schedule_episode || '';
    f.season.value=details.season || (!state.follow.id && f.kind.value==='tv' && f.tmdb_id.value ? '1' : '');
    f.provider.value=details.provider || '115';
    f.auto_save.checked=item.details ? Boolean(details.auto_save) : true;
    for (const field of ['source_url','target_cid','include','exclude']) f[field].value=details[field] || '';
    f.rule.innerHTML=options(state.config.rules.map(rule=>[rule.name,rule.name]), state.config.default_rule ? ('跟随默认：' + state.config.default_rule) : '跟随全局策略');
    f.rule.value=item.details ? (details.rule || '') : (state.config.default_rule || '');
    if(f.rule.selectedIndex<0) f.rule.selectedIndex=0;
    channelOptions(f.channels,f.provider.value,details.channel_ids || []);
    const chLabel = f.channels.closest('label');
    if (chLabel) chLabel.classList.toggle('hidden', f.channels.options.length === 0);
    text('syFollowTitle',state.follow.id?'编辑订阅任务':'添加订阅任务');
    text('syTMDBMatches','');
    issue('syFollowError','');
    hide('syTargetPicker',true);
    updateFollowEpisodeFields();
    open('syFollowDialog');
  }
  async function matchTMDB() {
    const f=formFields('syFollowForm');
    const id=f.tmdb_id.value.trim(), q=f.title.value.trim();
    if (!id && !q) return issue('syFollowError','输入标题或 TMDB ID');
    text('syTMDBMatches','查询中…');
    issue('syFollowError','');
    try {
      const result=await api('/api/sy/catalog?'+new URLSearchParams({id,q,kind:f.kind.value}));
      el('syTMDBMatches').replaceChildren();
      for(const item of result.items.slice(0,4)) {
        const button=document.createElement('button');
        button.type='button'; button.className='sy-link';
        button.textContent=item.title+(item.date?' '+item.date.slice(0,4):'');
        button.onclick=()=>{
          f.title.value=item.title; f.tmdb_id.value=item.id;
          if(validDay(item.schedule_day) && item.schedule_day >= dateKey()) f.day.value=item.schedule_day;
          if(item.schedule_episode) f.episode.value=item.schedule_episode;
          state.follow.poster=posterPath(item.poster);
          text('syTMDBMatches','已选用 '+item.title);
        };
        el('syTMDBMatches').append(button,'　');
      }
      if(!result.items.length) text('syTMDBMatches','没有匹配的影片');
    } catch(error) { text('syTMDBMatches',''); issue('syFollowError',error.message); }
  }
  async function saveFollow(event) {
    event.preventDefault();
    const f=dataOf(event.currentTarget);
    const {title,kind,day,episode,provider,source_url,target_cid,rule,include,exclude}=f;
    const details={tmdb_id:Number(f.tmdb_id||0),season:kind==='tv'?Number(f.season||0):0,poster:state.follow.poster,provider,auto_save:Boolean(f.auto_save),
      channel_ids:Array.from(formFields('syFollowForm').channels.selectedOptions,c=>c.value),source_url,target_cid,rule,include,exclude};
    const id=state.follow.id, button=event.submitter;
    button.disabled=true;
    issue('syFollowError','');
    try {
      await api('/api/sy/subscriptions'+(id?'/'+id:''),{method:id?'PUT':'POST',body:JSON.stringify({title,kind,day,episode,details})});
      close('syFollowDialog'); toast('订阅已保存');
      if(state.page==='sy-discover') loadCatalog();
      else if(state.page==='sy-subscriptions') loadSubscriptions();
    } catch(error) { issue('syFollowError',error.message); }
    finally { button.disabled=false; }
  }
  async function openShare(id) {
    const item=await api('/api/sy/subscriptions/'+id+'/share');
    state.share=id;
    text('syShareMedia',[item.title,item.episode].filter(Boolean).join(' · '));
    formFields('syShareForm').url.value=item.url || '';
    issue('syShareError','');
    open('syShareDialog');
  }
  async function saveShare(event) {
    event.preventDefault();
    const url=dataOf(event.currentTarget).url.trim();
    if(!url) return issue('syShareError','请填写已创建的 115 分享链接');
    const button=event.submitter;
    button.disabled=true;
    try {
      const item=await api('/api/sy/subscriptions/'+state.share+'/share',{method:'PUT',body:JSON.stringify({url})});
      await copy([item.title,item.episode,item.url].filter(Boolean).join('\n'));
      close('syShareDialog'); toast('分享内容已复制');
    } catch(error) { issue('syShareError',error.message); }
    finally { button.disabled=false; }
  }
  async function subscriptionAction(event) {
    const button=event.target.closest('button[data-action]');
    const sub=button && state.subs.find(item=>item.id===Number(button.dataset.index));
    if(!sub) return;
    try {
      switch(button.dataset.action) {
        case 'edit': await openFollow(sub); break;
        case 'share': await openShare(sub.id); break;
        case 'progress': await openIngest(sub); break;
        case 'season-pack': openSeasonPack(sub); break;
        case 'schedule': {
          button.disabled=true;
          try {
            const result=await api('/api/sy/subscriptions/'+sub.id+'/schedule',{method:'POST'});
            toast('已更新 '+result.episodes+' 集排期');
          } finally { button.disabled=false; }
          break;
        }
        case 'search': detailSearch({...sub,provider:sub.details.provider,poster:subPoster(sub.details.poster)},sub.id); break;
        case 'delete':
          if(confirm('删除这条订阅？')) {
            await api('/api/sy/subscriptions/'+sub.id,{method:'DELETE'});
            loadSubscriptions();
          }
      }
    } catch(error) { toast(error.message); }
  }
  const ingestStages={new:'待转存',pending:'正在转存',unconfirmed:'待核对',rejected:'转存失败',
    saved:'已转存 · 待整理',organize_failed:'整理失败',organized:'已整理 · 待生成 STRM',strm:'已生成 STRM',existed:'已存在'};
  const ingestRetries={receive:'重试转存',check:'核对转存',organize:'重试整理',sync:'重试生成 STRM'};
  let ingestSubscription;
  async function refreshIngest() {
    const id=ingestSubscription?.id;
    if(!id) return;
    const result=await api('/api/sy/subscriptions/'+id+'/progress');
    if(ingestSubscription?.id!==id) return;
    const search=result.search_error?'搜索失败 · '+result.search_error:
      result.checked_at?(result.matches?'已找到 '+result.matches+' 项资源':'搜索完成，暂无匹配资源'):'等待搜索';
    text('syIngestSummary',[search,result.in_library?'媒体库已检出 STRM':''].filter(Boolean).join(' · '));
    hide('syIngestRetrySearch',!result.search_error);
    el('syIngestFiles').innerHTML=result.files.length?result.files.map(item=>`<li class="sy-row">
      <div class="sy-row-title"><strong>${esc(item.name)}</strong><p class="sy-note">${esc([ingestStages[item.stage],item.message].filter(Boolean).join(' · '))}</p></div>
      ${item.retry?action('retry',item.id,ingestRetries[item.retry]):''}</li>`).join(''):'<li class="sy-empty">暂无转存记录</li>';
  }
  async function openIngest(sub) {
    ingestSubscription=sub;
    text('syIngestTitle','入库进度 · '+sub.title);
    text('syIngestSummary','正在读取…');
    issue('syIngestIssue','');
    hide('syIngestRetrySearch',true);
    el('syIngestFiles').replaceChildren();
    open('syIngestDialog');
    try { await refreshIngest(); } catch(error) { issue('syIngestIssue',error.message); }
  }
  let seasonPackSubscription;
  function resetSeasonPack() {
    el('sySeasonPackFiles').replaceChildren();
    text('sySeasonPackSummary','');
    issue('sySeasonPackError','');
    hide('sySeasonPackApply',true);
  }
  function openSeasonPack(sub) {
    seasonPackSubscription=sub;
    const form=el('sySeasonPackForm');
    form.reset();
    form.elements.url.value=sub.details.source_url || '';
    text('sySeasonPackTitle','整季按缺集转存 · '+sub.title);
    resetSeasonPack();
    open('sySeasonPackDialog');
  }
  async function runSeasonPack(event) {
    event.preventDefault();
    if(!seasonPackSubscription) return;
    const form=event.currentTarget;
    const fields=dataOf(form);
    const apply=event.submitter?.value==='apply';
    const buttons=[...form.querySelectorAll('button[type="submit"]')];
    for(const button of buttons) button.disabled=true;
    issue('sySeasonPackError','');
    try {
      const result=await api('/api/sy/subscriptions/'+seasonPackSubscription.id+'/season-transfer',{
        method:'POST',body:JSON.stringify({url:fields.url,password:fields.password,apply})
      });
      const ready=result.items.filter(item=>!item.status).length;
      const labels={ambiguous:'多个版本，已跳过',saved:'已转存',failed:'转存失败，请查看入库进度',claimed:'已有转存任务',waiting:'尚未处理'};
      text('sySeasonPackSummary',apply?'本次已转存 '+result.saved+' 集':
        (result.missing?'还有 '+result.missing+' 集到期待补，本分享可转存 '+ready+' 集':'没有到期且未处理的缺集'));
      el('sySeasonPackFiles').innerHTML=result.items.map(item=>`<li class="sy-row"><div>
        <strong>${esc(item.name)}</strong><p class="sy-note">第 ${item.episode} 集 · ${labels[item.status]||'可转存'}</p>
      </div></li>`).join('');
      hide('sySeasonPackApply',apply || !ready);
    } catch(error) { issue('sySeasonPackError',error.message); }
    finally { for(const button of buttons) button.disabled=false; }
  }
  const sourcePriorityLabels = {
    quality_first: '画质优先 · 同画质网盘优先',
    cloud_first: '网盘优先 · PT 兜底',
    pt_first: 'PT 优先 · 网盘兜底',
    cloud_only: '仅网盘',
    pt_only: '仅 PT',
  };
  const cloudSourceList = [
    ['pansou', 'PanSou 搜索'],
    ['tg', '公开频道'],
  ];
  const qualityLabelMap = {
    remux: 'Remux',
    bluray: 'BluRay',
    webdl: 'WEB-DL',
    dolby: '杜比/DV',
    hdr: 'HDR',
    zhsub: '中字',
  };
  const sortKeyLabels = {
    source: '来源优先',
    free: '免费促销',
    quality: '画质规格',
    seeders: '做种人数',
    size: '文件体积',
  };
  const defaultSortKeys = ['source', 'free', 'quality', 'seeders', 'size'];
  const presetRules = [
    {
      name: '网盘优先 · PT 免费兜底',
      description: '优先 115 网盘秒存，网盘没找到再自动抓 PT 免费高画质种',
      source_priority: 'cloud_first',
      resolutions: ['2160p', '1080p'],
      qualities: ['dolby', 'hdr', 'zhsub'],
      only_free: true,
      min_seeders: 1,
      include: '',
      exclude: '枪版,TC,TS,CAM,抢先版,预告',
      sort_order: ['source', 'free', 'quality', 'seeders', 'size'],
    },
    {
      name: '4K 质量优先（蓝光/杜比/中字）',
      description: '追求极致画质，优先 PT 4K Remux/蓝光/杜比中字免费种',
      source_priority: 'pt_first',
      resolutions: ['2160p', '1080p'],
      qualities: ['remux', 'bluray', 'dolby', 'hdr', 'zhsub'],
      only_free: true,
      min_seeders: 2,
      include: '',
      exclude: '枪版,TC,TS,CAM',
      sort_order: ['source', 'quality', 'free', 'seeders', 'size'],
    },
    {
      name: 'PT 仅免费 · 高做种均衡',
      description: '只从勾选的 PT 站点抓 Free/2xFree 免费种，按做种与画质择优',
      source_priority: 'pt_only',
      resolutions: ['2160p', '1080p'],
      qualities: ['webdl', 'bluray', 'zhsub'],
      only_free: true,
      min_seeders: 3,
      include: '',
      exclude: '枪版,TC,TS,CAM',
      sort_order: ['free', 'seeders', 'quality', 'size', 'source'],
    },
    {
      name: '纯网盘极速秒存',
      description: '仅走外部源 / 外部源 / 外部源 / 频道网盘链接，不动用 PT 带宽',
      source_priority: 'cloud_only',
      resolutions: ['2160p', '1080p'],
      qualities: ['dolby', 'hdr', 'zhsub'],
      only_free: false,
      include: '',
      exclude: '枪版,TC,TS,CAM,抢先版',
      sort_order: ['source', 'quality', 'free', 'seeders', 'size'],
    },
  ];
  let strategySortDraft = defaultSortKeys.slice();
  let strategyCloudDraft = [];
  let strategyCloudPriorityDraft = []; // [{ key, eqNext }]
  let strategyPTDraft = [];
  let strategyPTNonFreeDraft = [];
  let rulePTDraft = [];

  const defaultCloudPriorityGroups = ['pansou', 'tg'];
  const cloudLabelMap = Object.fromEntries(cloudSourceList);

  function flattenCloudPriority(groups) {
    const src = Array.isArray(groups) && groups.length ? groups : defaultCloudPriorityGroups;
    const out = [];
    const seen = new Set();
    src.forEach(g => {
      const parts = String(g || '').split('|').map(s => s.trim().toLowerCase()).filter(k => cloudLabelMap[k] && !seen.has(k));
      parts.forEach((k, idx) => {
        seen.add(k);
        out.push({ key: k, eqNext: idx < parts.length - 1 });
      });
    });
    for (const [k] of cloudSourceList) {
      if (!seen.has(k)) out.push({ key: k, eqNext: false });
    }
    if (out.length) out[out.length - 1].eqNext = false;
    return out;
  }

  function unflattenCloudPriority(flat) {
    const groups = [];
    let cur = [];
    (flat || []).forEach((it, idx) => {
      cur.push(it.key);
      if (!it.eqNext || idx === flat.length - 1) {
        groups.push(cur.join('|'));
        cur = [];
      }
    });
    return groups;
  }

  function renderStrategyCloudPriorityChips() {
    const box = el('syStrategyCloudPriorityChips');
    if (!box) return;
    box.innerHTML = strategyCloudPriorityDraft.map((it, idx) => `
      <span class="sy-sort-chip" draggable="true" data-cp-idx="${idx}" style="padding:3px 9px;cursor:grab;user-select:none;" title="按住左右拖动调整网盘站点顺序">
        <span style="opacity:.45;font-size:11px;margin-right:2px;">⋮⋮</span>
        <span>${esc(cloudLabelMap[it.key] || it.key)}</span>
      </span>
      ${idx < strategyCloudPriorityDraft.length - 1 ? `
        <button type="button" data-cp-op="${idx}" style="border:1px solid var(--border);border-radius:6px;padding:1px 6px;font-weight:800;cursor:pointer;background:${it.eqNext ? 'var(--purple-soft)' : 'var(--primary-soft)'};color:${it.eqNext ? 'var(--purple)' : 'var(--primary)'};" title="${it.eqNext ? '当前：同级（＝），点击切换 ＞' : '当前：优先（＞），点击切换 ＝ 同级'}">${it.eqNext ? '＝' : '＞'}</button>
      ` : ''}
    `).join('');
    box.querySelectorAll('.sy-sort-chip[draggable="true"]').forEach(chip => {
      chip.addEventListener('dragstart', e => {
        dragCloudPriIdx = Number(chip.dataset.cpIdx);
        chip.style.opacity = '0.4';
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', String(dragCloudPriIdx)); } catch {}
      });
      chip.addEventListener('dragend', () => {
        dragCloudPriIdx = -1;
        chip.style.opacity = '';
        box.querySelectorAll('.sy-sort-chip').forEach(el => { el.style.boxShadow = ''; });
      });
      chip.addEventListener('dragover', e => {
        const target = Number(chip.dataset.cpIdx);
        if (dragCloudPriIdx < 0 || dragCloudPriIdx === target) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        chip.style.boxShadow = '0 0 0 2px var(--primary)';
      });
      chip.addEventListener('dragleave', () => { chip.style.boxShadow = ''; });
      chip.addEventListener('drop', e => {
        const target = Number(chip.dataset.cpIdx);
        if (dragCloudPriIdx < 0 || dragCloudPriIdx === target) return;
        e.preventDefault();
        chip.style.boxShadow = '';
        const copy = strategyCloudPriorityDraft.slice();
        const [moved] = copy.splice(dragCloudPriIdx, 1);
        moved.eqNext = false;
        copy.splice(target, 0, moved);
        if (copy.length) copy[copy.length - 1].eqNext = false;
        strategyCloudPriorityDraft = copy;
        renderStrategyCloudPriorityChips();
      });
    });
  }

  function renderStrategyPTNonFreePills() {
    const box = el('syStrategyPTNonFreePills');
    if (!box) return;
    const sites = state.ptSites || [];
    if (!sites.length) {
      box.innerHTML = '<span class="sy-note">暂无可用 PT 站点</span>';
      return;
    }
    box.innerHTML = sites.map(site => {
      const idx = strategyPTNonFreeDraft.indexOf(site.id);
      const onState = idx >= 0;
      const badge = onState ? `①②③④⑤⑥⑦⑧⑨⑩`[idx] || `#${idx + 1}` : '';
      return `<button type="button" class="sy-toggle-pill is-pt" data-pt-nonfree-id="${site.id}" aria-pressed="${onState}" title="点击${onState ? '移出' : '加入'}非免费兜底白名单">${onState ? `${badge} ` : ''}${esc(site.name)}</button>`;
    }).join('');
  }

  async function loadPTSitesForStrategy() {
    try {
      const list = await api('/api/pt/sites');
      state.ptSites = Array.isArray(list) ? list : [];
    } catch {
      state.ptSites = state.ptSites || [];
    }
  }
  function normalizeSortKeys(list) {
    const out = [];
    for (const k of (Array.isArray(list) ? list : [])) {
      if (sortKeyLabels[k] && !out.includes(k)) out.push(k);
    }
    for (const k of defaultSortKeys) {
      if (!out.includes(k)) out.push(k);
    }
    return out;
  }
  let dragSortIdx = -1;
  let dragCloudPriIdx = -1;

  function renderSortChips() {
    const box = el('syStrategySortChips');
    if (!box) return;
    box.innerHTML = strategySortDraft.map((key, idx) => `
      <span class="sy-sort-chip" draggable="true" data-sort-idx="${idx}" style="cursor:grab;user-select:none;" title="按住左右拖动调整优先级">
        <span style="opacity:.45;font-size:11px;margin-right:2px;">⋮⋮</span>
        <span class="sy-sort-chip-idx">${idx + 1}</span>
        <span>${esc(sortKeyLabels[key] || key)}</span>
      </span>
    `).join('');
    box.querySelectorAll('.sy-sort-chip[draggable="true"]').forEach(chip => {
      chip.addEventListener('dragstart', e => {
        dragSortIdx = Number(chip.dataset.sortIdx);
        chip.style.opacity = '0.4';
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', String(dragSortIdx)); } catch {}
      });
      chip.addEventListener('dragend', () => {
        dragSortIdx = -1;
        chip.style.opacity = '';
        box.querySelectorAll('.sy-sort-chip').forEach(el => { el.style.boxShadow = ''; });
      });
      chip.addEventListener('dragover', e => {
        const target = Number(chip.dataset.sortIdx);
        if (dragSortIdx < 0 || dragSortIdx === target) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        chip.style.boxShadow = '0 0 0 2px var(--primary)';
      });
      chip.addEventListener('dragleave', () => { chip.style.boxShadow = ''; });
      chip.addEventListener('drop', e => {
        const target = Number(chip.dataset.sortIdx);
        if (dragSortIdx < 0 || dragSortIdx === target) return;
        e.preventDefault();
        chip.style.boxShadow = '';
        const copy = strategySortDraft.slice();
        const [moved] = copy.splice(dragSortIdx, 1);
        copy.splice(target, 0, moved);
        strategySortDraft = copy;
        renderSortChips();
      });
    });
  }
  function renderStrategyCloudPills() {
    const box = el('syStrategyCloudPills');
    if (!box) return;
    const activeAll = strategyCloudDraft.length === 0;
    box.innerHTML = cloudSourceList.map(([id, label]) => {
      const onState = activeAll || strategyCloudDraft.includes(id);
      return `<button type="button" class="sy-toggle-pill" data-cloud-src="${id}" aria-pressed="${onState}">${onState ? '✓ ' : ''}${esc(label)}</button>`;
    }).join('');
  }
  function renderStrategyPTPills() {
    const box = el('syStrategyPTPills');
    if (!box) return;
    const sites = state.ptSites || [];
    if (!sites.length) {
      box.innerHTML = '<span class="sy-note">尚未配置 PT 站点（可前往「PT 管理 → 站点管理」导入）</span>';
      text('syStrategyPTCount', '暂无可用 PT 站点');
      return;
    }
    const selSet = new Set(strategyPTDraft);
    box.innerHTML = sites.map(site => {
      const onState = selSet.has(site.id);
      const ready = site.has_cookie || site.has_api_key;
      const hint = !site.enabled ? '（已停用）' : (!ready ? '（缺凭证）' : '');
      return `<button type="button" class="sy-toggle-pill is-pt" data-pt-site-id="${site.id}" aria-pressed="${onState}" title="${esc(site.domain || site.base_url || '')}">${onState ? '✓ ' : ''}${esc(site.name)}${hint}</button>`;
    }).join('');
    text('syStrategyPTCount', strategyPTDraft.length ? `已选 ${strategyPTDraft.length} / ${sites.length} 个站点参与订阅` : '未勾选时不自动搜索 PT');
  }
  function syncCronPresetFromInput() {
    const preset = el('syStrategyCronPreset');
    const input = el('syStrategyCron');
    if (!preset || !input) return;
    const val = input.value.trim();
    const known = ['', '*/30 * * * *', '0 * * * *', '0 */3 * * *', '0 */6 * * *', '0 8 * * *'];
    preset.value = known.includes(val) ? val : 'custom';
  }
  function renderStrategy() {
    const form = el('syStrategyForm');
    if (!form || !state.config) return;
    const f = form.elements;
    const cfg = state.config;
    f.cron.value = cfg.cron || '';
    syncCronPresetFromInput();
    const ruleOpts = (cfg.rules || []).map(r => [r.name, r.name]);
    f.default_rule.innerHTML = options(ruleOpts, '不使用通用兜底规则');
    f.default_rule.value = cfg.default_rule || '';
    if (f.default_rule.selectedIndex < 0) f.default_rule.selectedIndex = 0;
    if (f.movie_default_rule) {
      f.movie_default_rule.innerHTML = options(ruleOpts, '跟随通用兜底规则');
      f.movie_default_rule.value = cfg.movie_default_rule || '';
      if (f.movie_default_rule.selectedIndex < 0) f.movie_default_rule.selectedIndex = 0;
    }
    if (f.tv_default_rule) {
      f.tv_default_rule.innerHTML = options(ruleOpts, '跟随通用兜底规则');
      f.tv_default_rule.value = cfg.tv_default_rule || '';
      if (f.tv_default_rule.selectedIndex < 0) f.tv_default_rule.selectedIndex = 0;
    }
    f.sub_source_priority.value = cfg.sub_source_priority || 'quality_first';
    if (f.sub_source_priority.selectedIndex < 0) f.sub_source_priority.value = 'cloud_first';
    f.search_on_add.checked = Boolean(cfg.search_on_add);
    f.skip_in_library.checked = cfg.skip_in_library !== false;
    f.sub_pt_only_free.checked = Boolean(cfg.sub_pt_only_free);
    f.sub_auto_push_qb.checked = Boolean(cfg.sub_auto_push_qb);
    if (f.sub_pt_min_free_hours) f.sub_pt_min_free_hours.value = cfg.sub_pt_min_free_hours != null ? cfg.sub_pt_min_free_hours : 6;
        strategySortDraft = normalizeSortKeys(cfg.sub_sort_order);
    strategyCloudDraft = Array.isArray(cfg.sub_cloud_sources) ? cfg.sub_cloud_sources.slice() : [];
    strategyCloudPriorityDraft = flattenCloudPriority(cfg.sub_cloud_priority);
    strategyPTDraft = Array.isArray(cfg.sub_pt_site_ids) ? cfg.sub_pt_site_ids.slice() : [];
    strategyPTNonFreeDraft = Array.isArray(cfg.sub_pt_non_free_site_ids) ? cfg.sub_pt_non_free_site_ids.slice() : [];
    renderSortChips();
    renderStrategyCloudPills();
    renderStrategyCloudPriorityChips();
    renderStrategyPTPills();
    renderStrategyPTNonFreePills();
  }
  async function saveStrategyForm(event) {
    event.preventDefault();
    const f = formFields('syStrategyForm');
    const cloudSources = strategyCloudDraft.length === cloudSourceList.length ? [] : strategyCloudDraft.slice();
    try {
      await saveConfig({
        cron: f.cron.value.trim(),
        search_on_add: Boolean(f.search_on_add.checked),
        default_rule: f.default_rule.value,
        movie_default_rule: f.movie_default_rule ? f.movie_default_rule.value : (state.config.movie_default_rule || ''),
        tv_default_rule: f.tv_default_rule ? f.tv_default_rule.value : (state.config.tv_default_rule || ''),
        skip_in_library: Boolean(f.skip_in_library.checked),
        sub_source_priority: f.sub_source_priority.value || 'quality_first',
        sub_pt_only_free: Boolean(f.sub_pt_only_free.checked),
        sub_pt_min_free_hours: f.sub_pt_min_free_hours ? Math.max(0, Math.min(168, parseInt(f.sub_pt_min_free_hours.value, 10) || 0)) : 0,
        sub_pt_non_free_site_ids: strategyPTNonFreeDraft.slice(),
        sub_auto_push_qb: Boolean(f.sub_auto_push_qb.checked),
        sub_sort_order: strategySortDraft.slice(),
        sub_cloud_sources: cloudSources,
        sub_cloud_priority: unflattenCloudPriority(strategyCloudPriorityDraft),
        sub_pt_site_ids: strategyPTDraft.slice(),
              });
      renderStrategy();
      renderRules();
      toast('订阅策略已保存');
    } catch (error) {
      toast(error.message);
    }
  }
  function renderRulePTPills() {
    const box = el('syRulePTPills');
    if (!box) return;
    const sites = state.ptSites || [];
    if (!sites.length) {
      box.innerHTML = '<span class="sy-note">暂无 PT 站点</span>';
      return;
    }
    const selSet = new Set(rulePTDraft);
    box.innerHTML = sites.map(site => {
      const onState = selSet.has(site.id);
      return `<button type="button" class="sy-toggle-pill is-pt" data-rule-pt-id="${site.id}" aria-pressed="${onState}">${onState ? '✓ ' : ''}${esc(site.name)}</button>`;
    }).join('');
  }
  function renderRules() {
    const rules = state.config.rules || [];
    const defName = state.config.default_rule || '';
    const movieDefName = state.config.movie_default_rule || '';
    const tvDefName = state.config.tv_default_rule || '';
    const siteNameMap = new Map((state.ptSites || []).map(s => [s.id, s.name]));
    el('syRuleList').innerHTML = rules.length ? rules.map((rule, i) => {
      const isDef = defName && rule.name === defName;
      const isMovieDef = movieDefName && rule.name === movieDefName;
      const isTVDef = tvDefName && rule.name === tvDefName;
      const tags = [];
      if (rule.source_priority && sourcePriorityLabels[rule.source_priority]) {
        tags.push(`<span class="sy-rule-tag is-accent">${esc(sourcePriorityLabels[rule.source_priority])}</span>`);
      }
      const isMatrix = Array.isArray(rule.dimension_ranks) && rule.dimension_ranks.length > 0 && rule.rule_mode !== 'tiers';
      if (isMatrix) {
        const activeDims = rule.dimension_ranks.filter(d => d.enabled !== false).length;
        tags.push(`<span class="sy-rule-tag is-accent">📊 ${activeDims} 维 ＞ 排序表</span>`);
      } else {
        const tierCnt = Array.isArray(rule.tier_items) && rule.tier_items.length
          ? rule.tier_items.filter(t => t.enabled !== false).length
          : (Array.isArray(rule.priority_tiers) ? rule.priority_tiers.length : 0);
        if (tierCnt > 0) {
          tags.push(`<span class="sy-rule-tag is-accent">${tierCnt} 级优先级</span>`);
        }
      }
      if (rule.min_resolution) {
        tags.push(`<span class="sy-rule-tag">最低 ${esc(rule.min_resolution.toUpperCase())}</span>`);
      }
      if (rule.strict_tier_match) {
        tags.push('<span class="sy-rule-tag is-pt">严格匹配</span>');
      }
      if (rule.enabled === false) {
        tags.push('<span class="sy-rule-tag">已停用</span>');
      }
      if (Array.isArray(rule.resolutions) && rule.resolutions.length) {
        tags.push(`<span class="sy-rule-tag">${esc(rule.resolutions.join(' > '))}</span>`);
      }
      if (Array.isArray(rule.qualities) && rule.qualities.length) {
        const qText = rule.qualities.map(q => qualityLabelMap[q] || q).join(' / ');
        tags.push(`<span class="sy-rule-tag">${rule.require_quality ? '必含 ' : '偏好 '}${esc(qText)}</span>`);
      }
      if (rule.only_free) tags.push('<span class="sy-rule-tag is-free">PT 仅 Free</span>');
      if (rule.min_seeders > 0) tags.push(`<span class="sy-rule-tag is-pt">做种 ≥ ${rule.min_seeders}</span>`);
      if (rule.min_size_gb > 0 || rule.max_size_gb > 0) {
        const range = `${rule.min_size_gb || 0}~${rule.max_size_gb ? rule.max_size_gb + 'GB' : '不限'}`;
        tags.push(`<span class="sy-rule-tag is-pt">体积 ${esc(range)}</span>`);
      }
      if (Array.isArray(rule.pt_site_ids) && rule.pt_site_ids.length) {
        const names = rule.pt_site_ids.map(id => siteNameMap.get(id) || ('#' + id)).slice(0, 3).join('、');
        const more = rule.pt_site_ids.length > 3 ? ` 等${rule.pt_site_ids.length}站` : '';
        tags.push(`<span class="sy-rule-tag is-pt">限站: ${esc(names + more)}</span>`);
      }
      const kwParts = [rule.include ? '含 ' + rule.include : '', rule.exclude ? '排 ' + rule.exclude : ''].filter(Boolean);
      return `<li class="sy-channel-card">
        <div class="sy-rule-card-head">
          <strong>${esc(rule.name)}</strong>
          ${isMovieDef ? '<span class="sy-rule-default-badge">🎬 电影默认</span>' : ''}
          ${isTVDef ? '<span class="sy-rule-default-badge">📺 剧集默认</span>' : ''}
          ${isDef ? '<span class="sy-rule-default-badge">★ 通用兜底</span>' : ''}
        </div>
        ${rule.description ? `<p class="sy-note" style="margin:4px 0 0">${esc(rule.description)}</p>` : ''}
        ${tags.length ? `<div class="sy-rule-tags">${tags.join('')}</div>` : ''}
        ${kwParts.length ? `<p class="sy-note sy-rule-detail">${esc(kwParts.join(' · '))}</p>` : ''}
        <div class="sy-card-actions">
          ${!isDef ? action('set-default', i, '设为默认') : ''}
          ${action('edit', i, '编辑')}
          ${action('delete', i, '删除')}
        </div>
      </li>`;
    }).join('') : '<li class="sy-empty">暂无优先级规则组，可点击右上角「✨ 导入推荐预设」一键生成 4 套常用策略</li>';
  }
  async function importPresetRules() {
    const existing = state.config.rules || [];
    const names = new Set(existing.map(r => r.name));
    const additions = presetRules.filter(p => !names.has(p.name));
    if (!additions.length) return toast('推荐预设规则已全部存在');
    const nextRules = [...existing, ...additions];
    const delta = { rules: nextRules };
    if (!state.config.default_rule) delta.default_rule = additions[0].name;
    try {
      await saveConfig(delta);
      renderStrategy();
      renderRules();
      toast(`已导入 ${additions.length} 套推荐规则`);
    } catch (error) {
      toast(error.message);
    }
  }
  function editRule(index=null) {
    state.rule = index;
    const item = state.config.rules[index] || {};
    const form = formFields('syRuleForm');
    form.name.value = item.name || '';
    form.name.readOnly = index !== null;
    form.description.value = item.description || '';
    form.source_priority.value = item.source_priority || '';
    form.include.value = item.include || '';
    form.exclude.value = item.exclude || '';
    const resSet = new Set(item.resolutions || []);
    for (const r of ['2160p', '1080p', '720p']) form['res_' + r].checked = resSet.has(r);
    const qualSet = new Set(item.qualities || []);
    for (const q of ['remux', 'bluray', 'webdl', 'dolby', 'hdr', 'zhsub']) form['qual_' + q].checked = qualSet.has(q);
    form.require_quality.checked = Boolean(item.require_quality);
    form.only_free.checked = Boolean(item.only_free);
    form.min_seeders.value = item.min_seeders || '';
    form.min_size_gb.value = item.min_size_gb || '';
    form.max_size_gb.value = item.max_size_gb || '';
    rulePTDraft = Array.isArray(item.pt_site_ids) ? item.pt_site_ids.slice() : [];
    renderRulePTPills();
    text('syRuleTitle', index === null ? '新建优先级规则组' : '编辑优先级规则组');
    issue('syRuleError', '');
    open('syRuleDialog');
  }
  async function saveRule(event) {
    event.preventDefault();
    const f = formFields('syRuleForm');
    const resolutions = ['2160p', '1080p', '720p'].filter(r => f['res_' + r].checked);
    const qualities = ['remux', 'bluray', 'webdl', 'dolby', 'hdr', 'zhsub'].filter(q => f['qual_' + q].checked);
    const rule = {
      name: f.name.value.trim(),
      description: f.description.value.trim(),
      source_priority: f.source_priority.value,
      resolutions,
      qualities,
      require_quality: Boolean(f.require_quality.checked),
      only_free: Boolean(f.only_free.checked),
      min_seeders: Number(f.min_seeders.value || 0),
      min_size_gb: Number(f.min_size_gb.value || 0),
      max_size_gb: Number(f.max_size_gb.value || 0),
      pt_site_ids: rulePTDraft.slice(),
      include: f.include.value.trim(),
      exclude: f.exclude.value.trim(),
    };
    const rules = (state.config.rules || []).slice();
    if (state.rule === null) rules.push(rule);
    else rules[state.rule] = rule;
    try {
      await saveConfig({ rules });
      close('syRuleDialog');
      renderStrategy();
      renderRules();
      toast('规则已保存');
    } catch (error) {
      issue('syRuleError', error.message);
    }
  }
  function renderSettings() {
    const f=formFields('sySettingsForm');
    if (!f) return;
    if (f.search_url) f.search_url.value=state.config.search_url || '';
    if (f.search_token) {
      f.search_token.value='';
      f.search_token.placeholder=state.config.has_token?'已保存，留空保留':'留空表示无令牌';
    }
    if (f.offline_target_cid) f.offline_target_cid.value=state.config.offline_target_cid || '';
    if (f.offline_target_path) f.offline_target_path.value=state.config.offline_target_path || (state.config.offline_target_cid ? ('CID ' + state.config.offline_target_cid) : '');
    hide('syOfflinePicker', true);
    if (f.cron) f.cron.value=state.config.cron || '';
    if (f.search_on_add) f.search_on_add.checked=Boolean(state.config.search_on_add);
    if (el('syProviderLimits')) {
      el('syProviderLimits').innerHTML=providers.map(([id,name])=>`<label>${name}<input name="limit-${id}" type="number" min="1" max="20" required value="${state.config.limits[id]||5}" /></label>`).join('');
    }
  }
  async function saveSettingsForm(event) {
    event.preventDefault();
    const fields=dataOf(event.currentTarget);
    try {
      const limits=Object.fromEntries(providers.map(([id])=>[id,Number(fields['limit-'+id])]));
      await saveConfig({
        search_url:fields.search_url,
        search_token:fields.search_token,
        offline_target_cid:fields.offline_target_cid,
        offline_target_path:fields.offline_target_path,
        cron:fields.cron,
        search_on_add:!!fields.search_on_add,
        limits
      });
      renderSettings(); toast('订阅配置已保存');
    } catch(error) { toast(error.message); }
  }

  let logs = [];
  let closeLogFeed, logRender;
  const logModules = { sync:'链接同步',organizer:'媒体归档',skymedia:'影视订阅' };
  function showLogs() {
    const filter=dataOf(el('syLogFilters'));
    const rows=logs.filter(log=>logModules[log.module] && (!filter.module || log.module===filter.module) &&
      (!filter.level || log.level===filter.level) && (!filter.q || log.message.toLowerCase().includes(filter.q.toLowerCase())));
    el('syLogRows').innerHTML=rows.length ? rows.map(log=>`<li class="sy-log-row">
      <time class="sy-row-detail">${esc(dateText(log.timestamp))}</time>
      <span class="sy-badge" data-status="${log.level==='ERROR'?'failed':log.level==='WARN'?'running':'success'}">${esc(logModules[log.module])}</span>
      <span class="sy-log-message">${esc(log.message)}</span></li>`).join('') :
      '<li class="sy-empty">暂无匹配日志</li>';
  }
  function stopLogs() {
    closeLogFeed?.();
    closeLogFeed = null;
    cancelAnimationFrame(logRender);
    logRender = null;
  }
  function scheduleLogRender() {
    if (logRender) return;
    logRender = requestAnimationFrame(() => {
      logRender = null;
      showLogs();
    });
  }
  function loadLogs() {
    stopLogs();
    closeLogFeed = watchRunLogs({
      connection: message => text('syLogConnection',message),
      reset: () => { logs = []; scheduleLogRender(); },
      append: entry => {
        if (!logModules[entry.module]) return;
        logs.unshift(entry);
        if (logs.length > 200) logs.pop();
        scheduleLogRender();
      },
    });
  }
  on('syLogRefresh','click',loadLogs);
  on('syLogFilters','input',()=>showLogs());
  on('syLogFilters','submit',event=>{event.preventDefault();showLogs();});

  on('syCatalogModes','click',event=>{
    const mode = event.target.closest('button[data-tab]')?.dataset.tab;
    if (mode && mode !== state.catalogMode) selectCatalogMode(mode);
  });
  on('syCatalogForm','submit',event=>{
    event.preventDefault();
    const fields = event.currentTarget.elements;
    const mode = state.catalogMode;
    if (mode === 'lists') {
      const id = catalogListID(fields.list_id.value);
      if (!id) {
        fields.list_id.setCustomValidity('请输入 TMDB 公开片单链接或编号');
        fields.list_id.reportValidity();
        return;
      }
      state.catalogList = id;
    } else if (mode.startsWith('douban')) {
      if (mode === 'douban-lists') {
        const list = fields.list_id.value.trim();
        if (!list) {
          fields.list_id.setCustomValidity('请输入豆瓣公开片单链接或豆列编号');
          fields.list_id.reportValidity();
          return;
        }
        if (list !== state.doubanList) fields.q.value = '';
        state.doubanList = list;
        state.doubanKeyword = fields.q.value.trim();
      } else {
        state.doubanKeyword = (el('syDoubanQuery')?.value || '').trim();
      }
    } else {
      state.catalogKeyword = fields.q.value.trim();
    }
    updateCatalogControls();
    loadCatalog();
  });
  on('syDoubanControls','click',event=>{
    const pill = event.target.closest('button[data-douban-key]');
    if (!pill) return;
    const key = pill.dataset.doubanKey;
    const val = pill.dataset.doubanVal || '';
    const map = { kind: 'doubanKind', chart: 'doubanChart', browseSort: 'doubanBrowseSort', sort: 'doubanSort', year: 'doubanYear', region: 'doubanRegion', genre: 'doubanGenre', status: 'doubanStatus' };
    const prop = map[key];
    if (!prop || state[prop] === val) return;
    state[prop] = val;
    if (key === 'kind') {
      const list = doubanCharts[val] || doubanCharts.movie;
      if (!list.some(([c]) => c === state.doubanChart)) state.doubanChart = 'realtime';
    }
    renderDoubanPills();
    loadCatalog();
  });
  on('syDoubanMoreToggle','click',()=>{
    state.doubanMoreOpen = !state.doubanMoreOpen;
    renderDoubanPills();
  });
  on('syDoubanQuery','input',event=>{
    if (!event.target.value.trim() && state.doubanKeyword) {
      state.doubanKeyword = '';
      loadCatalog();
    }
  });
  on('syCatalogForm','reset',event=>{
    event.preventDefault();
    const fields = event.currentTarget.elements;
    for (const name of ['q','sort','language','year','genre','status']) fields[name].value = '';
    state.catalogKeyword = '';
    updateCatalogControls();
    loadCatalog();
  });
  on('syCatalogForm','change',event=>{
    const name = event.target.name;
    if (name === 'kind') catalogGenres();
    if (name === 'kind' || event.target instanceof HTMLSelectElement) {
      updateCatalogControls();
      loadCatalog();
    }
  });
  on('syCatalogForm','input',event=>{
    if (event.target.name === 'list_id') event.target.setCustomValidity('');
    if (event.target.name === 'q' && !event.target.value.trim()) {
      const key = state.catalogMode.startsWith('douban') ? 'doubanKeyword' : 'catalogKeyword';
      if (state[key]) {
        state[key] = '';
        updateCatalogControls();
        loadCatalog();
      }
    }
  });
  on('syCatalogNext','click',()=>loadCatalog(state.catalogPage+1));
  on('syCatalogGrid','click',async event=>{
    const button=event.target.closest('button[data-action]');
    const item=button && state.catalog[Number(button.dataset.index)];
    if(!item) return;
    try {
      if(button.dataset.action==='search') detailSearch({...item,tmdb_id:item.id});
      if(button.dataset.action==='external') {
        const extUrl = item.douban_id
          ? 'https://movie.douban.com/subject/' + encodeURIComponent(item.douban_id) + '/'
          : (item.id ? 'https://www.themoviedb.org/' + (item.kind === 'tv' ? 'tv' : 'movie') + '/' + item.id : '');
        if (extUrl) window.open(extUrl, '_blank', 'noopener,noreferrer');
      }
      if(button.dataset.action==='share') await openShare(item.subscribed_id);
      if(button.dataset.action==='follow') {
        const sub=item.subscribed_id && (await loadSubscriptions()).find(entry=>entry.id===item.subscribed_id);
        await openFollow(sub || {...item,tmdb_id:item.id});
      }
    } catch(error) { toast(error.message); }
  });
  on('sySearchTabs','click',event=>{const button=event.target.closest('[data-tab]');if(button) selectSearch(button.dataset.tab);});
  on('sySearchProvider','change',event=>{
    channelOptions(el('sySearchChannel'),event.target.value);
    if ((state.config?.channels || []).some(c => c.active)) runSearchForm(false);
  });
  on('sySearchChannel','change',()=>{
    if ((state.config?.channels || []).some(c => c.active)) runSearchForm(false);
  });
  on('sySearchForm','submit',event=>{
    event.preventDefault();
    runSearchForm(event.submitter?.value==='refresh');
  });
  if (el('sySearchPTBtn')) {
    on('sySearchPTBtn','click',()=>{
      const form = el('sySearchForm');
      const kw = (form?.elements?.q?.value || '').trim();
      if (!kw) { toast('请先输入影视名称关键词'); return; }
      window.ptManager?.openSitePicker({
        keyword: kw,
        subtitle: kw,
        onConfirm: (siteIds, onlyFree) => {
          const params = new URLSearchParams(new FormData(form));
          params.set('pt_site_ids', siteIds.join(','));
          if (onlyFree) params.set('pt_only_free', '1');
          getResources(el('sySearchOutput'), params, { title: kw }, 0, 'pt');
        },
      });
    });
  }
  on('syDetailForm','submit',event=>{
    event.preventDefault();
    const dp = new URLSearchParams(new FormData(event.currentTarget));
    dp.set('skip_pt', '1');
    if (state.detail?.media?.tmdb_id && dp.get('q') === state.detail.media.title) {
      dp.set('tmdb_id', String(state.detail.media.tmdb_id));
      if (state.detail.media.kind) dp.set('kind', state.detail.media.kind);
    }
    getResources(el('syDetailOutput'),dp,state.detail.media,state.detail.subscription);
  });
  if (el('syDetailSearchPT')) {
    on('syDetailSearchPT','click',()=>{
      const fields = formFields('syDetailForm');
      const kw = (fields.q?.value || state.detail?.media?.title || '').trim();
      if (!kw) { toast('请先输入关键词'); return; }
      window.ptManager?.openSitePicker({
        keyword: kw,
        subtitle: kw,
        onConfirm: (siteIds, onlyFree) => {
          const dp = new URLSearchParams(new FormData(el('syDetailForm')));
          dp.set('pt_site_ids', siteIds.join(','));
          if (onlyFree) dp.set('pt_only_free', '1');
          if (state.detail?.media?.tmdb_id && dp.get('q') === state.detail.media.title) {
            dp.set('tmdb_id', String(state.detail.media.tmdb_id));
            if (state.detail.media.kind) dp.set('kind', state.detail.media.kind);
          }
          getResources(el('syDetailOutput'), dp, state.detail.media, 0, 'pt');
        },
      });
    });
  }
  on('syDetailDialog','close',()=>state.requests.delete(el('syDetailOutput')));
  on('sySearchOutput','click',resourceAction);
  on('syDetailOutput','click',resourceAction);
  on('sySearchOutput','change',resourceFilterChange);
  on('syDetailOutput','change',resourceFilterChange);
  on('syChannelGroups','click',channelAction);
  on('syChannelAdd','click',()=>editChannel());
  on('syChannelForm','submit',saveChannel);
  on('syChannelImport','click',()=>el('syChannelFile').click());
  on('syChannelExport','click',exportChannels);
  on('syChannelFile','change',importChannels);
  on('sySubsTabs','click',event=>{const button=event.target.closest('[data-tab]');if(button) selectSubs(button.dataset.tab);});
  on('sySubsFilter','input',renderSubscriptions);
  on('sySubsFilter','submit',event=>{event.preventDefault();renderSubscriptions();});
  on('sySubsList','click',subscriptionAction);
  on('sySeasonPackForm','submit',runSeasonPack);
  on('sySeasonPackForm','input',resetSeasonPack);
  on('syIngestRefresh','click',async()=>{
    issue('syIngestIssue','');
    try { await refreshIngest(); } catch(error) { issue('syIngestIssue',error.message); }
  });
  on('syIngestRetrySearch','click',()=>{
    if(!ingestSubscription) return;
    const sub=ingestSubscription;
    close('syIngestDialog');
    detailSearch({...sub,provider:sub.details.provider,poster:subPoster(sub.details.poster)},sub.id);
  });
  on('syIngestFiles','click',async event=>{
    const button=event.target.closest('[data-action="retry"]');
    if(!ingestSubscription || !button) return;
    button.disabled=true;
    issue('syIngestIssue','');
    try {
      await api('/api/sy/subscriptions/'+ingestSubscription.id+'/transfers/'+button.dataset.index+'/retry',{method:'POST'});
      toast('已重新执行当前步骤');
    } catch(error) { issue('syIngestIssue',error.message); }
    finally {
      button.disabled=false;
      try { await refreshIngest(); } catch(error) { issue('syIngestIssue',error.message); }
    }
  });
  on('syReloadSubs','click',loadSubscriptions);
  on('syOpenFollow','click',()=>openFollow().catch(error=>toast(error.message)));
  on('syFollowProvider','change',event=>channelOptions(el('syFollowChannels'),event.target.value));
  formFields('syFollowForm').kind.addEventListener('change',updateFollowEpisodeFields);
  formFields('syFollowForm').season.addEventListener('input',updateFollowEpisodeFields);
  function createFolderPicker(ids, onPicked) {
    let cur = null;
    async function browse(cid) {
      cur = null;
      hide(ids.box, false);
      text(ids.path, '正在读取 115 目录…');
      el(ids.dirs).replaceChildren();
      el(ids.parent).disabled = el(ids.select).disabled = true;
      try {
        cur = await api('/api/sy/transfer/folders?cid=' + encodeURIComponent(cid || '0'));
        text(ids.path, cur.path || '/');
        el(ids.dirs).innerHTML = (cur.dirs || []).map((item, i) =>
          '<li class="sy-row"><button type="button" class="sy-link" data-folder="' + i + '">' + esc(item.name) + '</button></li>'
        ).join('') || '<li class="sy-empty">此处没有子目录</li>';
        el(ids.parent).disabled = !cur.parent_cid || cur.cid === '0';
        el(ids.select).disabled = cur.cid === '0';
      } catch (error) { text(ids.path, error.message); }
    }
    on(ids.dismiss, 'click', () => hide(ids.box, true));
    on(ids.parent, 'click', () => { if (cur) browse(cur.parent_cid); });
    on(ids.select, 'click', () => {
      if (!cur || cur.cid === '0') return;
      onPicked(cur.cid, cur.path || '');
      hide(ids.box, true);
    });
    on(ids.dirs, 'click', event => {
      const index = event.target.closest('button')?.dataset.folder;
      if (index != null && cur?.dirs[index]) browse(cur.dirs[index].cid);
    });
    return { browse };
  }
  const followPicker = createFolderPicker(
    { box:'syTargetPicker', path:'syTargetPath', dirs:'syTargetDirs', parent:'syTargetParent', select:'syTargetSelect', dismiss:'syTargetDismiss' },
    cid => { formFields('syFollowForm').target_cid.value = cid; }
  );
  const transferPicker = createFolderPicker(
    { box:'syTransferPicker', path:'syTransferPickerPath', dirs:'syTransferPickerDirs', parent:'syTransferPickerParent', select:'syTransferPickerSelect', dismiss:'syTransferPickerDismiss' },
    (cid, path) => setTransferCustomTarget(cid, path)
  );
  const offlinePicker = createFolderPicker(
    { box:'syOfflinePicker', path:'syOfflinePickerPath', dirs:'syOfflinePickerDirs', parent:'syOfflinePickerParent', select:'syOfflinePickerSelect', dismiss:'syOfflinePickerDismiss' },
    (cid, path) => {
      const f = formFields('sySettingsForm');
      f.offline_target_cid.value = cid;
      f.offline_target_path.value = path || ('CID ' + cid);
    }
  );
  on('syOpenTargetPicker','click',()=>followPicker.browse(formFields('syFollowForm').target_cid.value || '0'));
  on('syTransferBrowseBtn','click',()=>{
    const checked = el('syTransferForm')?.querySelector('input[name="target_cid"]:checked')?.value || '0';
    transferPicker.browse(checked);
  });
  on('syOpenOfflinePicker','click',()=>offlinePicker.browse(formFields('sySettingsForm').offline_target_cid.value || '0'));
  on('syOfflineClearTarget','click',()=>{
    const f = formFields('sySettingsForm');
    f.offline_target_cid.value = '';
    f.offline_target_path.value = '';
    hide('syOfflinePicker', true);
  });
  on('syOpenManualTransfer','click',()=>openTransferModal('', '', 0));
  on('syPickTorrentBtn','click',()=>el('syTorrentFile')?.click());
  on('syTorrentFile','change',handleTorrentFilePick);
  on('syLookupTMDB','click',matchTMDB);
  on('syFollowForm','submit',saveFollow);
  on('syShareForm','submit',saveShare);
  on('syTransferForm','submit',transfer);
  for(const field of ['url','password']) formFields('syTransferForm')[field].addEventListener('input',event=>{
    resetTransfer();
    if (field === 'url' && /^(?:ed2k:\/\/|magnet:\?)/i.test(event.target.value.trim())) {
      selectPreferredTransferTarget(true);
    }
  });
  on('syAddRule','click',()=>editRule());
  on('syOpenRulesWorkbench','click',()=>{
    if (window.rulesWorkbench) window.rulesWorkbench.open();
    else editRule();
  });
  on('syImportPresetRules','click',importPresetRules);
  window.addEventListener('skystrm:sy-settings-updated', ev => {
    if (ev.detail && typeof ev.detail === 'object') {
      state.config = { ...state.config, ...ev.detail };
      try { renderStrategy(); renderRules(); } catch {}
    }
  });
  on('syStrategyForm','submit',saveStrategyForm);
  on('syStrategyCronPreset','change',event=>{
    const val = event.target.value;
    if (val !== 'custom') el('syStrategyCron').value = val;
  });
  on('syStrategyCron','input',syncCronPresetFromInput);
  on('syStrategySortChips','click',event=>{
    const btn = event.target.closest('[data-sort-move]');
    if (!btn) return;
    const idx = Number(btn.dataset.sortIdx);
    const dir = Number(btn.dataset.sortMove);
    const next = idx + dir;
    if (next < 0 || next >= strategySortDraft.length) return;
    const copy = strategySortDraft.slice();
    [copy[idx], copy[next]] = [copy[next], copy[idx]];
    strategySortDraft = copy;
    renderSortChips();
  });
  on('syStrategyCloudPills','click',event=>{
    const btn = event.target.closest('[data-cloud-src]');
    if (!btn) return;
    const id = btn.dataset.cloudSrc;
    let list = strategyCloudDraft.length === 0 ? cloudSourceList.map(([k]) => k) : strategyCloudDraft.slice();
    if (list.includes(id)) list = list.filter(x => x !== id);
    else list.push(id);
    if (list.length === 0) return toast('至少保留一个网盘来源，如不想搜网盘可将优先级设为「仅 PT」');
    strategyCloudDraft = list.length === cloudSourceList.length ? [] : list;
    renderStrategyCloudPills();
  });
  on('syStrategyCloudPriorityChips','click',event=>{
    const opBtn = event.target.closest('[data-cp-op]');
    if (opBtn) {
      const idx = Number(opBtn.dataset.cpOp);
      if (strategyCloudPriorityDraft[idx]) {
        strategyCloudPriorityDraft[idx].eqNext = !strategyCloudPriorityDraft[idx].eqNext;
        renderStrategyCloudPriorityChips();
      }
    }
  });
  on('syStrategyPTNonFreePills','click',event=>{
    const btn = event.target.closest('[data-pt-nonfree-id]');
    if (!btn) return;
    const id = Number(btn.dataset.ptNonfreeId);
    if (strategyPTNonFreeDraft.includes(id)) strategyPTNonFreeDraft = strategyPTNonFreeDraft.filter(x => x !== id);
    else strategyPTNonFreeDraft = [...strategyPTNonFreeDraft, id];
    renderStrategyPTNonFreePills();
  });
  on('syStrategyPTNonFreeClear','click',()=>{
    strategyPTNonFreeDraft = [];
    renderStrategyPTNonFreePills();
  });
  on('syStrategyPTPills','click',event=>{
    const btn = event.target.closest('[data-pt-site-id]');
    if (!btn) return;
    const id = Number(btn.dataset.ptSiteId);
    if (strategyPTDraft.includes(id)) strategyPTDraft = strategyPTDraft.filter(x => x !== id);
    else strategyPTDraft = [...strategyPTDraft, id];
    renderStrategyPTPills();
  });
  on('syStrategyPTSelectAll','click',()=>{
    strategyPTDraft = (state.ptSites || []).filter(s => s.enabled && s.search_enabled && (s.has_cookie || s.has_api_key)).map(s => s.id);
    renderStrategyPTPills();
  });
  on('syStrategyPTClear','click',()=>{
    strategyPTDraft = [];
    renderStrategyPTPills();
  });
  on('syRulePTPills','click',event=>{
    const btn = event.target.closest('[data-rule-pt-id]');
    if (!btn) return;
    const id = Number(btn.dataset.rulePtId);
    if (rulePTDraft.includes(id)) rulePTDraft = rulePTDraft.filter(x => x !== id);
    else rulePTDraft = [...rulePTDraft, id];
    renderRulePTPills();
  });
  on('syRuleList','click',async event=>{
    const button=event.target.closest('[data-action]');
    if(!button) return;
    const i=Number(button.dataset.index);
    if(button.dataset.action==='edit') {
      if (window.rulesWorkbench) return window.rulesWorkbench.open(i);
      return editRule(i);
    }
    if(button.dataset.action==='set-default') {
      const rule = state.config.rules[i];
      if (!rule) return;
      try { await saveConfig({default_rule:rule.name}); renderStrategy(); renderRules(); toast('已设为默认规则：'+rule.name); }
      catch(error) { toast(error.message); }
      return;
    }
    if(!confirm('删除这条订阅规则？')) return;
    try {
      const target = state.config.rules[i];
      const nextRules = state.config.rules.filter((_,index)=>i!==index);
      const delta = {rules:nextRules};
      if (target && state.config.default_rule === target.name) delta.default_rule = '';
      await saveConfig(delta);
      renderStrategy();
      renderRules();
    } catch(error) { toast(error.message); }
  });
  on('syRuleForm','submit',saveRule);
  on('sySettingsForm','submit',saveSettingsForm);
  document.querySelectorAll('[data-sy-close]').forEach(button=>button.onclick=()=>close(button.dataset.syClose));
  document.addEventListener('error',event=>{
    if(event.target instanceof HTMLImageElement && event.target.parentElement?.classList.contains('sy-poster')) event.target.remove();
  },true);
  for(const [id,all] of [['sySearchProvider','全部网盘'],['sySubsProvider','全部网盘'],['syFollowProvider',''],['syEditChannelProvider',''],['syDetailProvider','全部网盘']]) el(id).innerHTML=options(providers,all);
  const now=new Date().getFullYear();
  el('syCatalogYear').innerHTML=options([...Array.from({length:8},(_,i)=>[now-i,now-i]),...[2020,2010,2000,1990,1980].map(y=>[y+'s',y+' 年代'])],'全部');
  catalogGenres();
  window.SkyMedia={
    stopLogs,
    navigate(page, subtab) {
      state.page=page;
      if(page==='sy-logs') loadLogs();
      else stopLogs();
      if(page==='sy-discover') loadCatalog();
      if(page==='sy-search') selectSearch(state.searchTab);
      if(page==='sy-subscriptions') {
        const nextTab = subtab || (state.subsTab === 'config' ? 'movie' : state.subsTab);
        selectSubs(nextTab);
      }
      else {
        for(const button of document.querySelectorAll('#syGroupSub [aria-current]')) button.removeAttribute('aria-current');
        window.syDashboard.setCalendarHost(false);
      }
    },
  };
})();
