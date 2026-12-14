(() => {
  'use strict';

  const $ = id => document.getElementById(id);
  const esc = s => String(s ?? '').replace(/[&<>"']/g, m => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[m]));

  const state = {
    presets: [],
    sites: [],
    config: null,
    jobs: [],
    logs: [],
    pollTimer: null,
    editingSiteId: 0,
    searchCatalog: [],
    searchQuery: '',
    lastPickedKeyword: '',
    lastPickedSiteCount: 0,
    lastPickedOnlyFree: false,
    searchItems: [],
    searchErrors: {},
    searchSort: 'default',
    searchView: 'card',
    openFilterPop: '',
    searchFilters: {
      site: new Set(),
      season: new Set(),
      episode: new Set(),
      promo: new Set(),
      codec: new Set(),
      quality: new Set(),
      resolution: new Set(),
      team: new Set(),
      feature: new Set(),
    },
    pushedSet: new Set(),
    pickerSelected: new Set(),
    pickerCallback: null,
  };

  function fmtTime(v) {
    if (!v) return '—';
    const d = new Date(v);
    if (Number.isNaN(d.getTime())) return String(v);
    const pad = n => String(n).padStart(2, '0');
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())} ${pad(d.getHours())}:${pad(d.getMinutes())}`;
  }

  function fmtBytes(b) {
    const n = Number(b || 0);
    if (!n || n <= 0) return '—';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0, val = n;
    while (val >= 1024 && i < units.length - 1) { val /= 1024; i++; }
    return `${val.toFixed(i >= 3 ? 2 : 1)} ${units[i]}`;
  }

  function fmtHours(sec) {
    const s = Number(sec || 0);
    if (s <= 0) return '0.0h';
    return (s / 3600).toFixed(1) + 'h';
  }

  function statusBadge(st) {
    const map = {
      queued: ['排队中', 'is-muted'],
      downloading: ['qB 下载中', 'is-primary'],
      uploading: ['上传 115 中', 'is-purple'],
      rapid_hold: ['待秒传重试', 'is-warn'],
      seeding: ['已入库 · 保种中', 'is-success'],
      cleaned: ['已清理完成', 'is-muted'],
      failed: ['失败', 'is-danger'],
    };
    const [label, cls] = map[st] || [st || '未知', 'is-muted'];
    return `<span class="pt-badge ${cls}"><i class="pt-badge-dot"></i>${esc(label)}</span>`;
  }

  function isToday(v) {
    if (!v) return false;
    const d = new Date(v);
    if (Number.isNaN(d.getTime())) return false;
    const now = new Date();
    return d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
  }

  function checkinBadge(st) {
    if (st === 'ok') return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;color:var(--success);background:var(--success-soft);">签到成功</span>`;
    if (st === 'already') return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;color:var(--primary);background:var(--primary-soft);">已签/免签</span>`;
    if (st === 'failed') return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;color:var(--danger);background:var(--danger-soft);">失败</span>`;
    if (st === 'off') return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;color:var(--muted);background:var(--surface-sub);border:1px solid var(--border);">无需签到</span>`;
    return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;color:var(--orange);background:var(--warn-soft);">今日未签</span>`;
  }

  function loginBadge(st) {
    if (st === 'ok') return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;color:var(--success);background:var(--success-soft);">今日已登录</span>`;
    if (st === 'failed') return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;color:var(--danger);background:var(--danger-soft);">登录异常</span>`;
    return `<span style="padding:2px 7px;border-radius:999px;font-size:11px;color:var(--muted);background:var(--surface-sub);">未记录</span>`;
  }

  async function ensurePresets() {
    if (state.presets.length) return state.presets;
    state.presets = (await api('/api/pt/presets').catch(() => [])) || [];
    const sel = $('ptPresetSelect');
    if (sel) {
      sel.innerHTML = `<option value="">-- 选择主流 PT 站点模板一键填充（或手动填写） --</option>` +
        state.presets.map(p => `<option value="${esc(p.key)}">${esc(p.name)} (${esc(p.domain)}) · 保种 ${p.min_seed_hours}h</option>`).join('');
    }
    return state.presets;
  }

  async function loadSites() {
    await ensurePresets();
    const [sites, cfg] = await Promise.all([
      api('/api/pt/sites').catch(() => []),
      api('/api/pt/config').catch(() => null),
    ]);
    state.sites = sites || [];
    state.config = cfg;

    const enabledSites = state.sites.filter(s => s.enabled);
    const checkinSites = enabledSites.filter(s => s.checkin_enabled);
    let chkOk = 0, chkFail = 0, chkUnrec = 0;
    checkinSites.forEach(s => {
      if (isToday(s.last_checkin_at)) {
        if (s.last_checkin_status === 'ok' || s.last_checkin_status === 'already') chkOk++;
        else if (s.last_checkin_status === 'failed') chkFail++;
        else chkUnrec++;
      } else {
        chkUnrec++;
      }
    });
    const chkPending = chkFail + chkUnrec;

    const loginSites = enabledSites.filter(s => s.login_enabled !== false);
    let loginOk = 0, loginFail = 0, loginUnrec = 0;
    loginSites.forEach(s => {
      const todayChkOk = isToday(s.last_checkin_at) && (s.last_checkin_status === 'ok' || s.last_checkin_status === 'already');
      const todayLogin = isToday(s.last_login_at);
      if (todayChkOk || (todayLogin && s.last_login_status === 'ok')) loginOk++;
      else if (todayLogin && s.last_login_status === 'failed') loginFail++;
      else loginUnrec++;
    });

    const enabledSearch = enabledSites.filter(s => s.search_enabled && (s.has_cookie || s.has_api_key)).length;
    if ($('ptKpiCheckin')) $('ptKpiCheckin').textContent = `${chkOk}/${checkinSites.length}`;
    if ($('ptKpiCheckinSub')) {
      const planTxt = cfg?.checkin_cron_enabled && cfg?.checkin_today_target ? ` · 计划 ${cfg.checkin_today_target}` : '';
      $('ptKpiCheckinSub').textContent = `失败 ${chkFail} · 未记录 ${chkUnrec}${planTxt}`;
    }
    if ($('ptKpiPending')) $('ptKpiPending').textContent = String(chkPending);
    if ($('ptKpiPendingSub')) $('ptKpiPendingSub').textContent = `失败 ${chkFail} · 未记录 ${chkUnrec}`;
    if ($('ptKpiLogin')) $('ptKpiLogin').textContent = `${loginOk}/${loginSites.length}`;
    if ($('ptKpiLoginSub')) $('ptKpiLoginSub').textContent = `异常 ${loginFail} · 未记录 ${loginUnrec}`;
    if ($('ptStatSearch')) $('ptStatSearch').textContent = `${enabledSearch}/${state.sites.length}`;
    if ($('ptStatSync')) {
      $('ptStatSync').textContent = cfg?.last_cookie_sync_msg || (cfg?.cookiecloud_uuid ? '已配置 CookieCloud，点击上方按钮同步' : '未配置 CookieCloud');
    }
    if (cfg) {
      if ($('ptSitesCheckinCron')) $('ptSitesCheckinCron').checked = Boolean(cfg.checkin_cron_enabled);
      if ($('ptSitesCheckinTime')) $('ptSitesCheckinTime').value = cfg.checkin_time || '08:15';
      if ($('ptSitesCheckinRand')) $('ptSitesCheckinRand').value = String(cfg.checkin_random_minutes ?? 60);
      if ($('ptSitesCheckinWindowHint')) {
        if (cfg.checkin_cron_enabled) {
          const randMin = Number(cfg.checkin_random_minutes ?? 60);
          const todayTxt = cfg.checkin_today_target ? `今日随机执行：${cfg.checkin_today_target}` : '已开启每日随机签到';
          $('ptSitesCheckinWindowHint').textContent = randMin > 0 ? `🎲 ${todayTxt}（随机窗口 +${randMin}分）` : `⏰ ${todayTxt}`;
        } else {
          $('ptSitesCheckinWindowHint').textContent = '已关闭自动签到';
        }
      }
    }

    const toggleBtn = (id, field, on, onLabel, offLabel, onFg, onBg, onBd) => {
      const fg = on ? onFg : 'var(--muted)';
      const bg = on ? onBg : 'var(--surface-sub)';
      const bd = on ? (onBd || 'var(--border-strong)') : 'var(--border)';
      return `<button type="button" onclick="ptManager.toggleFlag(${id},'${field}',${!on})" style="padding:2px 8px;border-radius:999px;border:1px solid ${bd};background:${bg};color:${fg};font-size:11px;font-weight:600;cursor:pointer;line-height:1.4;">${on ? onLabel : offLabel}</button>`;
    };

    const tbody = $('ptSitesTbody');
    if (tbody) {
      if (!state.sites.length) {
        tbody.innerHTML = `<tr><td colspan="7" style="text-align:center;padding:28px;color:var(--muted);">
          暂无已添加的 PT 站点。你可以先在「PT 与 qB 配置」中填入 CookieCloud UUID 与密码后点击上方<b>「☁️ CookieCloud 自动导入」</b>，或点击<b>「＋ 添加 PT 站点」</b>从预设模板添加。
        </td></tr>`;
      } else {
        tbody.innerHTML = state.sites.map(s => {
          const authBadge = s.site_type === 'mteam'
            ? (s.has_api_key ? `<span style="color:var(--success);font-weight:600;">x-api-key ✓</span>` : `<span style="color:var(--danger);">缺少 x-api-key</span>`)
            : (s.has_cookie ? `<span style="color:var(--success);font-weight:600;">Cookie ✓</span>` : `<span style="color:var(--danger);">缺少 Cookie</span>`);
          const pills = [
            toggleBtn(s.id, 'checkin_enabled', Boolean(s.checkin_enabled), '签到 ✓', '签到 ✕', 'var(--success)', 'var(--success-soft)', 'rgba(34,197,94,.32)'),
            toggleBtn(s.id, 'login_enabled', s.login_enabled !== false, '登录 ✓', '登录 ✕', 'var(--success)', 'var(--success-soft)', 'rgba(34,197,94,.32)'),
            toggleBtn(s.id, 'search_enabled', Boolean(s.search_enabled), '搜索 ✓', '搜索 ✕', 'var(--primary)', 'var(--primary-soft)', 'rgba(59,130,246,.32)'),
            toggleBtn(s.id, 'use_proxy', Boolean(s.use_proxy), '代理 ↗', '直连', 'var(--purple)', 'var(--purple-soft)', 'rgba(139,92,246,.32)'),
            s.only_free ? `<span style="padding:2px 6px;border-radius:999px;font-size:10.5px;background:var(--warn-soft);color:var(--orange);font-weight:600;">仅Free</span>` : '',
          ].filter(Boolean).join(' ');

          const todayChk = isToday(s.last_checkin_at);
          const todayChkSucceeded = todayChk && (s.last_checkin_status === 'ok' || s.last_checkin_status === 'already');
          const todayChkStatus = !s.checkin_enabled
            ? (todayChkSucceeded ? s.last_checkin_status : 'off')
            : (todayChk ? s.last_checkin_status : '');
          const todayChkMsg = !s.checkin_enabled
            ? (todayChkSucceeded ? (s.last_checkin_msg || '') : '已关闭自动签到')
            : (todayChk ? (s.last_checkin_msg || '') : '等待今日签到');
          const todayLogin = isToday(s.last_login_at);
          const todayLoginStatus = (todayChkSucceeded || (todayLogin && s.last_login_status === 'ok'))
            ? 'ok'
            : (todayLogin && s.last_login_status === 'failed' ? 'failed' : '');
          const todayLoginMsg = todayLogin && s.last_login_msg
            ? s.last_login_msg
            : (todayChkSucceeded ? '今日签到已登录' : '点击「测连」或签到后更新');

          return `<tr>
            <td>
              <div style="font-weight:600;color:var(--text);">${esc(s.name)}</div>
              <div style="font-size:11.5px;color:var(--muted);">${esc(s.domain)} · <span style="text-transform:uppercase;">${esc(s.site_type)}</span></div>
            </td>
            <td>${authBadge}</td>
            <td><span style="font-weight:600;">${Number(s.min_seed_hours) < 0 ? '<span style="color:var(--success);">♾️ 永久</span>' : ((s.min_seed_hours || 24) + 'h')}</span></td>
            <td style="white-space:nowrap;">${pills}</td>
            <td>
              <div>${checkinBadge(todayChkStatus)}</div>
              <div style="font-size:11px;color:var(--muted);margin-top:2px;max-width:220px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(todayChkMsg)}">${esc(todayChkMsg)}</div>
            </td>
            <td>
              <div>${loginBadge(todayLoginStatus)}</div>
              <div style="font-size:11px;color:var(--muted);margin-top:2px;max-width:190px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(todayLoginMsg)}">${esc(todayLoginMsg)}</div>
            </td>
            <td style="white-space:nowrap;text-align:right;">
              <button type="button" class="btn btn-default" style="padding:4px 8px;font-size:12px;" onclick="ptManager.probeOne(${s.id})">测连</button>
              <button type="button" class="btn btn-default" style="padding:4px 8px;font-size:12px;" onclick="ptManager.checkinOne(${s.id})">签到</button>
              <button type="button" class="btn btn-default" style="padding:4px 8px;font-size:12px;" onclick="ptManager.openSiteModal(${s.id})">编辑</button>
              <button type="button" class="btn btn-default" style="padding:4px 8px;font-size:12px;color:#dc2626;" onclick="ptManager.deleteSite(${s.id})">删除</button>
            </td>
          </tr>`;
        }).join('');
      }
    }
  }

  function applyPreset() {
    const key = $('ptPresetSelect')?.value || '';
    const p = state.presets.find(x => x.key === key);
    if (!p) return;
    $('ptSiteName').value = p.name;
    $('ptSiteDomain').value = p.domain;
    $('ptSiteBaseURL').value = p.base_url;
    $('ptSiteType').value = p.site_type;
    $('ptSiteCheckinPath').value = p.checkin_path || '/attendance.php';
    $('ptSiteSearchPath').value = p.search_path || '/torrents.php';
    $('ptSiteMinSeedHours').value = String(p.min_seed_hours || 24);
    $('ptSiteCheckinEnabled').checked = Boolean(p.checkin_enabled);
    $('ptSiteSearchEnabled').checked = true;
    $('ptSiteEnabled').checked = true;
    syncSiteTypeFields();
    if ($('ptPresetNote')) {
      $('ptPresetNote').textContent = p.note || '';
      $('ptPresetNote').classList.toggle('hidden', !p.note);
    }
  }

  function syncSiteTypeFields() {
    const isMTeam = ($('ptSiteType')?.value || 'nexusphp') === 'mteam';
    if ($('ptAPIKeyRow')) $('ptAPIKeyRow').style.display = isMTeam ? '' : 'none';
    if ($('ptCookieHint')) {
      $('ptCookieHint').textContent = isMTeam
        ? '新版 M-Team 馒头请前往「控制台 → 实验室 → 存取令牌」创建并填入 x-api-key（免 Cookie 即可搜索与下载）'
        : '可直接留空并通过「CookieCloud 一键同步」自动填充，或从浏览器 F12 复制整段 Cookie';
    }
  }

  async function openSiteModal(siteId = 0) {
    await ensurePresets();
    state.editingSiteId = siteId || 0;
    const site = siteId ? state.sites.find(s => s.id === siteId) : null;
    $('ptSiteModalTitle').textContent = site ? `编辑 PT 站点 · ${site.name}` : '添加 PT 站点';
    if ($('ptPresetSelect')) $('ptPresetSelect').value = '';
    if ($('ptPresetNote')) $('ptPresetNote').classList.add('hidden');
    $('ptSiteName').value = site?.name || '';
    $('ptSiteDomain').value = site?.domain || '';
    $('ptSiteBaseURL').value = site?.base_url || '';
    $('ptSiteType').value = site?.site_type || 'nexusphp';
    $('ptSiteCookie').value = '';
    $('ptSiteCookie').placeholder = site?.has_cookie ? '已保存加密 Cookie（留空保持不变）' : '粘贴浏览器 Cookie 或通过 CookieCloud 同步';
    $('ptSiteAPIKey').value = '';
    $('ptSiteAPIKey').placeholder = site?.has_api_key ? '已保存加密 x-api-key（留空保持不变）' : 'M-Team 控制台存取令牌 x-api-key';
    $('ptSitePasskey').value = '';
    $('ptSitePasskey').placeholder = site?.has_passkey ? '已保存加密 Passkey（留空保持不变）' : '可选，部分站点下载种子需附带 passkey';
    $('ptSiteUA').value = site?.user_agent || '';
    $('ptSiteCheckinPath').value = site?.checkin_path || '/attendance.php';
    $('ptSiteSearchPath').value = site?.search_path || '/torrents.php';
    $('ptSiteMinSeedHours').value = String(site?.min_seed_hours ?? 24);
    $('ptSitePriority').value = String(site?.priority ?? 10);
    $('ptSiteCheckinEnabled').checked = site ? Boolean(site.checkin_enabled) : true;
    if ($('ptSiteLoginEnabled')) $('ptSiteLoginEnabled').checked = site ? (site.login_enabled !== false) : true;
    $('ptSiteSearchEnabled').checked = site ? Boolean(site.search_enabled) : true;
    $('ptSiteOnlyFree').checked = Boolean(site?.only_free);
    $('ptSiteUseProxy').checked = Boolean(site?.use_proxy);
    $('ptSiteEnabled').checked = site ? Boolean(site.enabled) : true;
    syncSiteTypeFields();
    if (typeof openModal === 'function') {
      openModal('ptSiteModal');
    } else if ($('ptSiteModal')) {
      $('ptSiteModal').classList.remove('hidden');
    }
  }

  async function saveSite() {
    const payload = {
      id: state.editingSiteId || 0,
      name: $('ptSiteName').value.trim(),
      domain: $('ptSiteDomain').value.trim(),
      base_url: $('ptSiteBaseURL').value.trim(),
      site_type: $('ptSiteType').value,
      cookie: $('ptSiteCookie').value.trim(),
      api_key: $('ptSiteAPIKey').value.trim(),
      passkey: $('ptSitePasskey').value.trim(),
      user_agent: $('ptSiteUA').value.trim(),
      checkin_path: $('ptSiteCheckinPath').value.trim(),
      search_path: $('ptSiteSearchPath').value.trim(),
      min_seed_hours: parseInt($('ptSiteMinSeedHours').value || '24', 10) || 0,
      priority: parseInt($('ptSitePriority').value || '10', 10) || 10,
      checkin_enabled: $('ptSiteCheckinEnabled').checked,
      login_enabled: $('ptSiteLoginEnabled') ? $('ptSiteLoginEnabled').checked : true,
      search_enabled: $('ptSiteSearchEnabled').checked,
      only_free: $('ptSiteOnlyFree').checked,
      use_proxy: $('ptSiteUseProxy').checked,
      enabled: $('ptSiteEnabled').checked,
    };
    if (!payload.base_url && !payload.domain) {
      toast('请填写站点域名或网址');
      return;
    }
    try {
      const url = state.editingSiteId ? `/api/pt/sites/${state.editingSiteId}` : '/api/pt/sites';
      const method = state.editingSiteId ? 'PUT' : 'POST';
      await api(url, { method, body: JSON.stringify(payload) });
      closeModal('ptSiteModal');
      toast('PT 站点已保存');
      await loadSites();
    } catch (e) {
      toast('保存失败: ' + e.message);
    }
  }

  async function deleteSite(id) {
    const site = state.sites.find(s => s.id === id);
    const name = site?.name || `#${id}`;
    if (!confirm(`确定删除 PT 站点「${name}」吗？`)) return;
    try {
      await api(`/api/pt/sites/${id}`, { method: 'DELETE' });
      toast('已删除站点');
      await loadSites();
    } catch (e) {
      toast('删除失败: ' + e.message);
    }
  }

  async function toggleFlag(id, field, nextVal) {
    try {
      await api(`/api/pt/sites/${id}/flags`, {
        method: 'PATCH',
        body: JSON.stringify({ [field]: Boolean(nextVal) }),
      });
      await loadSites();
    } catch (e) {
      toast('切换失败: ' + e.message);
    }
  }

  async function probeOne(id) {
    toast('正在测试该站点直连与代理连通性…');
    try {
      const rep = await api(`/api/pt/sites/${id}/probe`, { method: 'POST' });
      toast(`[${rep.site_name}] ${rep.message}`);
      await loadSites();
    } catch (e) {
      toast('测连失败: ' + e.message);
    }
  }

  async function probeAll() {
    const btn = $('btnPtProbeAll');
    if (btn) { btn.disabled = true; btn.textContent = '🧭 测连识别中…'; }
    toast('正在并发测试全部站点的直连与代理路径，请稍候…');
    try {
      const res = await api('/api/pt/sites/probe-all', { method: 'POST' });
      toast(res.message || '智能识别完成');
      const box = $('ptProbeSummary');
      if (box && Array.isArray(res.items)) {
        box.classList.remove('hidden');
        box.innerHTML = `<div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:6px;">
          <b>🧭 智能测连结果：${esc(res.message || '')}</b>
          <button type="button" class="btn btn-default" style="padding:2px 8px;font-size:11px;" onclick="document.getElementById('ptProbeSummary').classList.add('hidden')">收起</button>
        </div>` +
          `<div style="display:grid;grid-template-columns:repeat(auto-fit,minmax(260px,1fr));gap:6px;">` +
          res.items.map(it => `<div style="padding:5px 8px;border-radius:6px;background:var(--surface);border:1px solid ${it.ok ? 'rgba(34,197,94,.38)' : 'rgba(239,68,68,.38)'};">
            <span style="font-weight:600;">${esc(it.site_name)}</span>
            <span style="margin-left:4px;font-size:11px;color:${it.use_proxy ? 'var(--purple)' : 'var(--text-2)'};">[${it.use_proxy ? '代理' : '直连'}]</span>
            <div style="font-size:11.5px;color:${it.ok ? 'var(--success)' : 'var(--danger)'};margin-top:2px;">${esc(it.message)}</div>
          </div>`).join('') + `</div>`;
      }
      await loadSites();
    } catch (e) {
      toast('智能识别失败: ' + e.message);
    } finally {
      if (btn) { btn.disabled = false; btn.textContent = '🧭 智能识别代理'; }
    }
  }

  async function checkinOne(id) {
    toast('正在执行站点签到…');
    try {
      const res = await api(`/api/pt/sites/${id}/checkin`, { method: 'POST' });
      toast(`[${res.site_name}] ${res.message || res.status}`);
      await loadSites();
    } catch (e) {
      toast('签到失败: ' + e.message);
    }
  }

  async function loginAll() {
    const btn = $('btnPtLoginAll');
    if (btn) { btn.disabled = true; btn.textContent = '↪ 模拟登录中…'; }
    toast('正在对今日未登录站点执行轻量模拟登录保活…');
    try {
      const res = await api('/api/pt/login/all', { method: 'POST' });
      toast(`模拟登录完成：新登录 ${res.success} / 今日已登跳过 ${res.skipped} / 异常 ${res.failed}`);
      await loadSites();
    } catch (e) {
      toast('模拟登录失败: ' + e.message);
    } finally {
      if (btn) { btn.disabled = false; btn.textContent = '↪ 模拟登录'; }
    }
  }

  async function checkinAll() {
    toast('正在批量签到所有启用站点…');
    try {
      const res = await api('/api/pt/checkin/all', { method: 'POST' });
      toast(`签到完成：成功 ${res.success} / 已签 ${res.already} / 失败 ${res.failed}`);
      await loadSites();
    } catch (e) {
      toast('批量签到失败: ' + e.message);
    }
  }

  async function saveCheckinSchedule() {
    const enabled = Boolean($('ptSitesCheckinCron')?.checked);
    const startTime = ($('ptSitesCheckinTime')?.value || '').trim() || '08:15';
    const randMin = Math.max(0, Math.min(360, parseInt($('ptSitesCheckinRand')?.value || '60', 10) || 0));
    try {
      const cur = state.config || await api('/api/pt/config');
      const payload = {
        ...cur,
        cookiecloud_password: '',
        qb_password: '',
        tr_password: '',
        checkin_cron_enabled: enabled,
        checkin_time: startTime,
        checkin_random_minutes: randMin,
      };
      const saved = await api('/api/pt/config', { method: 'PUT', body: JSON.stringify(payload) });
      state.config = saved;
      toast(enabled
        ? `已保存每日自动签到：${startTime} 起随机延迟 0~${randMin} 分钟${saved?.checkin_today_target ? '（今日计划 ' + saved.checkin_today_target + '）' : ''}`
        : '已关闭每日自动签到');
      await loadSites();
    } catch (e) {
      toast('保存自动签到计划失败: ' + e.message);
    }
  }

  async function syncCookieCloud(autoImport = true) {
    toast(autoImport ? '正在从 CookieCloud 同步并自动导入站点…' : '正在从 CookieCloud 同步 Cookie…');
    try {
      const res = await api('/api/pt/cookiecloud/sync', {
        method: 'POST',
        body: JSON.stringify({ auto_import: autoImport, browser_ua: navigator.userAgent || '' }),
      });
      toast(res.message || '同步完成');
      await loadSites();
      if ($('ptCookieSyncStatus')) $('ptCookieSyncStatus').textContent = res.message || '同步完成';
    } catch (e) {
      toast('CookieCloud 同步失败: ' + e.message);
      if ($('ptCookieSyncStatus')) $('ptCookieSyncStatus').textContent = '失败: ' + e.message;
    }
  }

  function normalizeWebUIUrl(raw, stripSuffix = '') {
    let s = String(raw || '').trim();
    if (!s) return '';
    if (!/^https?:\/\//i.test(s)) s = 'http://' + s;
    try {
      const u = new URL(s);
      if (u.hostname === '127.0.0.1' || u.hostname === 'localhost') {
        u.hostname = window.location.hostname || u.hostname;
      }
      if (stripSuffix && u.pathname.toLowerCase().endsWith(stripSuffix.toLowerCase())) {
        u.pathname = u.pathname.slice(0, -stripSuffix.length) || '/';
      }
      return u.toString();
    } catch {
      return s;
    }
  }

  function updateDownloaderQuickLinks() {
    const cfg = state.config || {};
    const qbLink = $('ptOpenQBLink');
    if (qbLink) {
      const qbHref = normalizeWebUIUrl(cfg.qb_url);
      if (qbHref) {
        qbLink.href = qbHref;
        qbLink.title = '新标签页打开 qBittorrent WebUI：' + qbHref;
        qbLink.classList.remove('hidden');
      } else {
        qbLink.classList.add('hidden');
      }
    }
    const trLink = $('ptOpenTRLink');
    if (trLink) {
      const trHref = cfg.tr_enabled ? normalizeWebUIUrl(cfg.tr_url, '/transmission/rpc') : '';
      if (trHref) {
        trLink.href = trHref;
        trLink.title = '新标签页打开 Transmission WebUI：' + trHref;
        trLink.classList.remove('hidden');
      } else {
        trLink.classList.add('hidden');
      }
    }
  }

  // --- Downloads & Seeding ---
  async function loadDownloads(triggerPoll = false) {
    try {
      if (!state.config) {
        state.config = await api('/api/pt/config').catch(() => null);
      }
      updateDownloaderQuickLinks();
      const jobs = triggerPoll
        ? await api('/api/pt/downloads/poll', { method: 'POST' })
        : await api('/api/pt/downloads');
      state.jobs = jobs || [];
      renderDownloads();
      if (triggerPoll) toast('已同步 qB / TR 最新状态');
    } catch (e) {
      if (triggerPoll) toast('刷新 qB 状态失败: ' + e.message);
    }
  }

  function renderDownloads() {
    const tbody = $('ptDownloadsTbody');
    if (!tbody) return;
    const sumEl = $('ptDownloadsSummary');
    if (sumEl) {
      const total = state.jobs.length;
      const dlCnt = state.jobs.filter(j => j.status === 'downloading' || j.status === 'queued').length;
      const holdCnt = state.jobs.filter(j => j.status === 'rapid_hold').length;
      const seedCnt = state.jobs.filter(j => j.status === 'seeding').length;
      sumEl.innerHTML = total
        ? `<span class="pt-meta-chip is-blue">共 ${total} 项</span>`
          + (dlCnt ? `<span class="pt-meta-chip is-purple">下载中 ${dlCnt}</span>` : '')
          + (holdCnt ? `<span class="pt-meta-chip is-warn">待秒传 ${holdCnt}</span>` : '')
          + (seedCnt ? `<span class="pt-meta-chip is-green">保种中 ${seedCnt}</span>` : '')
        : '';
    }
    if (!state.jobs.length) {
      tbody.innerHTML = `<tr><td colspan="6" style="text-align:center;padding:28px;color:var(--muted);">
        暂无 PT 下载与保种任务。你可以前往左侧 <a href="javascript:void(0)" onclick="switchTab('pt-search')" style="color:var(--primary);font-weight:600;text-decoration:none;">「🔍 PT 搜索」</a> 选站搜种，或在「资源管理 → 搜索 / 发现」中筛选 <b>PT 站点</b> 一键推送至 qBittorrent。
      </td></tr>`;
      return;
    }
    tbody.innerHTML = state.jobs.map(j => {
      const dlPct = Math.round(Math.min(1, Math.max(0, Number(j.progress || 0))) * 100);
      const upPct = Math.round(Math.min(1, Math.max(0, Number(j.upload_progress || 0))) * 100);
      const isForever = Number(j.min_seed_hours) < 0;
      const reqSec = isForever ? 1 : Math.max(1, Number(j.min_seed_hours || 24) * 3600);
      const seedPct = isForever ? 100 : Math.round(Math.min(1, Math.max(0, Number(j.seeding_seconds || 0) / reqSec)) * 100);
      const tags = [
        j.rapid_uploaded ? '<span class="pt-meta-chip is-green">⚡ 秒传</span>' : '',
        j.organized ? '<span class="pt-meta-chip is-blue">📚 已触发整理</span>' : '',
        j.seeding_client === 'tr' ? '<span class="pt-meta-chip is-green">🌱 TR保种</span>' : '',
        j.tr_transfer_status === 'transferring' ? '<span class="pt-meta-chip is-purple">🔄 转TR校验中</span>' : '',
      ].filter(Boolean).join(' ');

      const actions = [];
      if (j.status === 'rapid_hold') {
        actions.push(`<button type="button" class="btn btn-primary" style="padding:4px 9px;font-size:11.5px;" onclick="ptManager.retryUpload(${j.id}, false)" title="立即重新尝试 115 秒传（不消耗上行）">⚡ 试秒传</button>`);
        actions.push(`<button type="button" class="btn btn-default" style="padding:4px 9px;font-size:11.5px;color:var(--primary);" onclick="ptManager.retryUpload(${j.id}, true)" title="跳过秒传等待，立即走真实上传">⬆ 实传</button>`);
      } else if (j.status === 'failed' || (j.progress >= 0.999 && !j.uploaded_at && j.status !== 'uploading')) {
        actions.push(`<button type="button" class="btn btn-primary" style="padding:4px 9px;font-size:11.5px;" onclick="ptManager.retryUpload(${j.id}, false)">重试上传</button>`);
      }
      if (j.progress >= 0.999 && j.status !== 'cleaned' && j.seeding_client !== 'tr' && j.tr_transfer_status !== 'transferring') {
        const trBtnLabel = j.tr_transfer_status === 'failed' ? '🌱 重试转TR' : '🌱 转TR保种';
        actions.push(`<button type="button" class="btn btn-default" style="padding:4px 9px;font-size:11.5px;color:var(--success);" onclick="ptManager.transferToTR(${j.id})">${trBtnLabel}</button>`);
      }
      if (j.status !== 'cleaned') {
        actions.push(`<button type="button" class="btn btn-default" style="padding:4px 9px;font-size:11.5px;color:var(--orange);" onclick="ptManager.cleanupJob(${j.id})">删种清理</button>`);
      } else {
        actions.push(`<button type="button" class="btn btn-default" style="padding:4px 9px;font-size:11.5px;color:var(--muted);" onclick="ptManager.removeJob(${j.id})">移除</button>`);
      }

      const trNotice = j.tr_transfer_status === 'failed' && j.tr_transfer_msg
        ? `<div style="font-size:11.5px;color:var(--danger);background:var(--danger-soft);border:1px solid rgba(239,68,68,.28);border-radius:7px;padding:4px 8px;margin-top:5px;max-width:420px;word-break:break-word;">⚠ 转种 TR 失败：${esc(j.tr_transfer_msg)}</div>`
        : (j.tr_transfer_status === 'transferring' && j.tr_transfer_msg
          ? `<div style="font-size:11.5px;color:var(--purple);margin-top:4px;max-width:420px;">🔄 ${esc(j.tr_transfer_msg)}</div>`
          : (j.tr_transfer_status === 'done' && j.tr_transfer_msg
            ? `<div style="font-size:11px;color:var(--success);margin-top:3px;max-width:420px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(j.tr_transfer_msg)}">✓ ${esc(j.tr_transfer_msg)}</div>`
            : ''));

      return `<tr>
        <td>
          <div style="font-weight:600;color:var(--text);max-width:370px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(j.title)}">${esc(j.title)}</div>
          <div style="font-size:11.5px;color:var(--muted);margin-top:4px;display:flex;align-items:center;flex-wrap:wrap;gap:5px;">
            <span>${esc(j.site_name || 'PT')} · ${fmtBytes(j.size_bytes)}</span>${tags}
          </div>
          ${j.error_msg ? `<div style="font-size:11.5px;color:${j.status === 'rapid_hold' ? 'var(--orange)' : 'var(--danger)'};margin-top:4px;max-width:420px;word-break:break-all;">${j.status === 'rapid_hold' ? '⏳ ' : '⚠ '}${esc(j.error_msg)}</div>` : ''}
          ${trNotice}
        </td>
        <td>${statusBadge(j.status)}</td>
        <td style="min-width:125px;">
          <div class="pt-prog-head"><span>qB</span><b>${dlPct}%</b></div>
          <div class="pt-prog-track"><div class="pt-prog-fill is-dl" style="width:${dlPct}%;"></div></div>
        </td>
        <td style="min-width:125px;">
          <div class="pt-prog-head"><span>115</span><b>${upPct}%</b></div>
          <div class="pt-prog-track"><div class="pt-prog-fill is-up" style="width:${upPct}%;"></div></div>
        </td>
        <td style="min-width:148px;">
          <div class="pt-prog-head">
            <span>${j.seeding_client === 'tr' ? 'TR ' : ''}${fmtHours(j.seeding_seconds)}</span>
            <button type="button" class="pt-seed-pill${isForever ? ' is-forever' : ''}" title="点击单独调整该资源的保种时长或设为永久保种" onclick="ptManager.openSeedHoursModal(${j.id})">${isForever ? '♾️ 永久 ✎' : ('/ ' + (j.min_seed_hours || 24) + 'h ✎')}</button>
          </div>
          <div class="pt-prog-track"><div class="pt-prog-fill ${seedPct >= 100 ? 'is-done' : 'is-seed'}" style="width:${seedPct}%;"></div></div>
        </td>
        <td style="white-space:nowrap;text-align:right;">${actions.join(' ')}</td>
      </tr>`;
    }).join('');
  }

  // --- Site Picker Modal (多级规则-style) ---
  function getSearchableSites() {
    return (state.sites || []).filter(s => s.enabled && (s.has_cookie || s.has_api_key));
  }

  function loadSavedPickerSelection(sites) {
    try {
      const raw = localStorage.getItem('skystrm_pt_picker_ids');
      if (raw) {
        const arr = JSON.parse(raw);
        if (Array.isArray(arr) && arr.length) {
          const valid = new Set(sites.map(s => s.id));
          const kept = arr.filter(id => valid.has(id));
          if (kept.length) return new Set(kept);
        }
      }
    } catch {}
    return new Set(sites.filter(s => s.search_enabled !== false).map(s => s.id));
  }

  function renderSitePicker() {
    const sites = getSearchableSites();
    const total = sites.length;
    const selCount = [...state.pickerSelected].filter(id => sites.some(s => s.id === id)).length;
    if ($('ptPickerCountText')) $('ptPickerCountText').textContent = `已选择 ${selCount}/${total} 个站点`;
    const toggleBtn = $('ptPickerToggleAllBtn');
    if (toggleBtn) {
      const allSelected = total > 0 && selCount === total;
      toggleBtn.textContent = allSelected ? '⊗ 取消全选' : '✓ 全选站点';
      toggleBtn.style.background = allSelected ? '#ef4444' : '#7c3aed';
    }
    const grid = $('ptPickerGrid');
    if (!grid) return;
    if (!total) {
      grid.innerHTML = `<div style="grid-column:1/-1;text-align:center;padding:24px;color:var(--muted);">暂无可用 PT 站点，请先在「站点管理」中添加站点并同步 Cookie。</div>`;
      return;
    }
    grid.innerHTML = sites.map(s => {
      const checked = state.pickerSelected.has(s.id);
      const shortName = s.name.replace(/\s*\([^)]*\)\s*$/, '').trim() || s.name;
      return `<button type="button" onclick="ptManager.togglePickerSite(${s.id})" style="display:flex;align-items:center;gap:8px;padding:9px 14px;border-radius:999px;border:1.5px solid ${checked ? 'rgba(139,92,246,.55)' : 'var(--border)'};background:${checked ? 'var(--purple-soft)' : 'var(--surface-2)'};color:${checked ? 'var(--purple)' : 'var(--text-2)'};font-size:13px;font-weight:${checked ? '600' : '500'};cursor:pointer;text-align:left;transition:all .15s;">
        <span style="width:18px;height:18px;border-radius:999px;display:inline-flex;align-items:center;justify-content:center;font-size:11px;flex-shrink:0;background:${checked ? '#7c3aed' : 'var(--border-strong)'};color:#fff;">${checked ? '✓' : ''}</span>
        <span style="overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(s.name)}">${esc(shortName)}</span>
      </button>`;
    }).join('');
  }

  async function openSitePicker({ keyword, subtitle = '', onConfirm }) {
    if (!state.sites.length) {
      state.sites = (await api('/api/pt/sites').catch(() => [])) || [];
    }
    const sites = getSearchableSites();
    state.pickerSelected = loadSavedPickerSelection(sites);
    state.pickerCallback = onConfirm || null;
    if ($('ptPickerTargetBadge')) {
      $('ptPickerTargetBadge').textContent = subtitle || keyword || '';
    }
    renderSitePicker();
    const dlg = $('ptSitePickerDialog');
    if (dlg) {
      if (dlg.open) dlg.close();
      dlg.showModal();
    }
  }

  function closeSitePicker() {
    const dlg = $('ptSitePickerDialog');
    if (dlg?.open) dlg.close();
  }

  function togglePickerSite(id) {
    if (state.pickerSelected.has(id)) state.pickerSelected.delete(id);
    else state.pickerSelected.add(id);
    renderSitePicker();
  }

  function togglePickerAll() {
    const sites = getSearchableSites();
    const allSelected = sites.length > 0 && sites.every(s => state.pickerSelected.has(s.id));
    if (allSelected) {
      state.pickerSelected.clear();
    } else {
      state.pickerSelected = new Set(sites.map(s => s.id));
    }
    renderSitePicker();
  }

  function confirmSitePicker() {
    const ids = [...state.pickerSelected];
    if (!ids.length) {
      toast('请至少勾选 1 个 PT 站点');
      return;
    }
    try { localStorage.setItem('skystrm_pt_picker_ids', JSON.stringify(ids)); } catch {}
    const onlyFree = Boolean($('ptPickerOnlyFree')?.checked);
    const cb = state.pickerCallback;
    closeSitePicker();
    if (cb) cb(ids, onlyFree);
  }

  // --- Step 1: Poster-first search, Step 2: Site picker, Step 3: PT results ---
  function renderPosterCandidates(q, items) {
    const box = $('ptQuickSearchResult');
    if (!box) return;
    box.classList.remove('hidden');
    if (!items.length) {
      box.innerHTML = `<div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;padding:12px 14px;border-radius:10px;background:var(--surface-2);border:1px solid var(--border);">
        <span style="font-size:13px;color:var(--muted);">未匹配到「${esc(q)}」的影视海报条目，可直接按关键词选站搜种：</span>
        <button type="button" class="btn btn-primary" onclick="ptManager.openDirectPicker()">🌐 选择站点直接搜「${esc(q)}」</button>
      </div>`;
      return;
    }
    box.innerHTML = `
      <div style="display:flex;align-items:center;justify-content:space-between;gap:10px;flex-wrap:wrap;margin-bottom:12px;">
        <div style="font-size:16px;font-weight:700;color:var(--purple);">电影、电视剧：${esc(q)} <span style="font-size:12px;font-weight:400;color:var(--muted);margin-left:6px;">点击任意海报选择要搜索的 PT 站点</span></div>
        <button type="button" class="btn btn-default" style="padding:4px 10px;font-size:12px;" onclick="ptManager.openDirectPicker()">跳过海报，直接选站搜「${esc(q)}」</button>
      </div>
      <div style="display:grid;grid-template-columns:repeat(auto-fill,minmax(145px,1fr));gap:14px;">
        ${items.map((it, idx) => {
          const kindLabel = it.kind === 'tv' ? '电视剧' : '电影';
          const year = (it.date || '').slice(0, 4);
          const score = it.score > 0 ? Number(it.score).toFixed(1) : '';
          const posterHTML = typeof window.syPosterImage === 'function' && it.poster
            ? window.syPosterImage(it.poster, idx < 6)
            : (it.poster ? `<img src="${esc(it.poster)}" loading="lazy" style="width:100%;height:100%;object-fit:cover;" />` : '');
          return `<div onclick="ptManager.selectPosterForSearch(${idx})" style="cursor:pointer;border-radius:12px;overflow:hidden;border:1px solid var(--border);background:var(--surface);transition:transform .16s,box-shadow .16s;" onmouseenter="this.style.transform='translateY(-3px)';this.style.boxShadow='0 10px 24px rgba(109,40,217,.18)'" onmouseleave="this.style.transform='';this.style.boxShadow=''">
            <div style="position:relative;aspect-ratio:2/3;background:linear-gradient(135deg,#1e293b,#334155);overflow:hidden;">
              ${posterHTML || `<div style="width:100%;height:100%;display:flex;align-items:center;justify-content:center;color:#94a3b8;font-size:28px;">🎬</div>`}
              <span style="position:absolute;top:7px;left:7px;padding:2px 7px;border-radius:999px;font-size:11px;font-weight:600;background:rgba(15,23,42,.72);color:#fff;backdrop-filter:blur(4px);">${kindLabel}</span>
              ${it.in_library
                ? `<span title="媒体库已入库" style="position:absolute;top:7px;right:7px;width:22px;height:22px;border-radius:999px;background:#16a34a;color:#fff;font-size:12px;font-weight:800;display:inline-flex;align-items:center;justify-content:center;box-shadow:0 2px 6px rgba(0,0,0,.3);">✓</span>`
                : (score ? `<span style="position:absolute;top:7px;right:7px;padding:2px 6px;border-radius:6px;font-size:11px;font-weight:700;background:rgba(245,158,11,.92);color:#fff;">${score}</span>` : '')}
            </div>
            <div style="padding:8px 9px;">
              <div style="font-weight:600;font-size:12.5px;color:var(--text);overflow:hidden;text-overflow:ellipsis;white-space:nowrap;" title="${esc(it.title)}">${esc(it.title)}</div>
              <div style="font-size:11px;color:var(--muted);margin-top:2px;">${year || '未知年份'} · 点击选站搜种</div>
            </div>
          </div>`;
        }).join('')}
      </div>`;
  }

  async function quickSearch() {
    const q = $('ptQuickSearchInput')?.value.trim() || '';
    if (!q) { toast('请输入影视关键词'); return; }
    state.searchQuery = q;
    const box = $('ptQuickSearchResult');
    if (box) {
      box.classList.remove('hidden');
      box.innerHTML = `<div style="padding:18px;color:var(--muted);text-align:center;">正在检索「${esc(q)}」的影视条目…</div>`;
    }
    try {
      const [tvRes, movieRes] = await Promise.all([
        api('/api/sy/catalog?kind=tv&q=' + encodeURIComponent(q)).catch(() => ({ items: [] })),
        api('/api/sy/catalog?kind=movie&q=' + encodeURIComponent(q)).catch(() => ({ items: [] })),
      ]);
      const merged = [];
      const seen = new Set();
      const pushList = (arr, kind) => {
        (arr || []).forEach(it => {
          const key = `${kind}:${it.id || it.title}`;
          if (seen.has(key)) return;
          seen.add(key);
          merged.push({ ...it, kind: it.kind || kind });
        });
      };
      // Interleave TV & movie top matches so both show up early like 多级规则
      const tvArr = tvRes?.items || [];
      const mvArr = movieRes?.items || [];
      const maxLen = Math.max(tvArr.length, mvArr.length);
      for (let i = 0; i < maxLen && merged.length < 18; i++) {
        if (i < tvArr.length) pushList([tvArr[i]], 'tv');
        if (i < mvArr.length) pushList([mvArr[i]], 'movie');
      }
      state.searchCatalog = merged;
      renderPosterCandidates(q, merged);
    } catch (e) {
      state.searchCatalog = [];
      renderPosterCandidates(q, []);
    }
  }

  function selectPosterForSearch(idx) {
    const item = state.searchCatalog[idx];
    if (!item) return;
    const year = (item.date || '').slice(0, 4);
    const kindLabel = item.kind === 'tv' ? '电视剧' : '电影';
    openSitePicker({
      keyword: item.title,
      subtitle: `${kindLabel} · ${item.title}${year ? ' (' + year + ')' : ''}`,
      onConfirm: (siteIds, onlyFree) => runPTSearch(item.title, siteIds, onlyFree, item),
    });
  }

  function openDirectPicker() {
    const q = state.searchQuery || $('ptQuickSearchInput')?.value.trim() || '';
    if (!q) return;
    openSitePicker({
      keyword: q,
      subtitle: `关键词 · ${q}`,
      onConfirm: (siteIds, onlyFree) => runPTSearch(q, siteIds, onlyFree, null),
    });
  }

  // --- Rich Torrent Metadata Parser & 多级规则 v3 Card Grid + Multi-Filter Bar ---
  function shortSiteName(raw) {
    const s = String(raw || '').trim();
    if (/m-team|馒头/i.test(s)) return '馒头';
    const stripped = s.replace(/\s*\([^)]*\)\s*$/, '').trim();
    return stripped || s || 'PT';
  }

  function relTimeText(raw) {
    if (!raw) return '';
    const d = new Date(String(raw).replace(' ', 'T'));
    if (Number.isNaN(d.getTime())) return String(raw);
    const diffSec = Math.max(0, Math.floor((Date.now() - d.getTime()) / 1000));
    if (diffSec < 3600) return `${Math.max(1, Math.floor(diffSec / 60))} 分钟前`;
    if (diffSec < 86400) return `${Math.floor(diffSec / 3600)} 小时前`;
    const days = Math.floor(diffSec / 86400);
    if (days < 30) return `${days} 天前`;
    if (days < 365) return `${Math.floor(days / 30)} 个月前`;
    return `${Math.floor(days / 365)} 年前`;
  }

  function parseTorrentMeta(it, searchKeyword) {
    const title = String(it.title || '');
    const sub = String(it.subtitle || '');
    const text = title + ' ' + sub;

    // Season & Episode
    let season = '';
    let episode = '';
    const seMatch = title.match(/\bS(\d{1,2})\s*E(\d{1,4}(?:\s*-\s*E?\d{1,4})?)\b/i);
    if (seMatch) {
      season = 'S' + seMatch[1].padStart(2, '0');
      episode = 'E' + seMatch[2].replace(/\s+/g, '').toUpperCase();
    } else {
      const sOnly = title.match(/\bS(\d{1,2})(?:\s*-\s*S(\d{1,2}))?\b/i);
      if (sOnly) season = 'S' + sOnly[1].padStart(2, '0') + (sOnly[2] ? '-S' + sOnly[2].padStart(2, '0') : '');
      else {
        const cnS = sub.match(/第\s*(\d{1,2})\s*季/);
        if (cnS) season = 'S' + cnS[1].padStart(2, '0');
      }
      const eOnly = title.match(/\b(?:EP?|Episode)\s*(\d{1,4}(?:\s*-\s*\d{1,4})?)\b/i) || sub.match(/第\s*(\d{1,4}(?:\s*-\s*\d{1,4})?)\s*集/);
      if (eOnly) episode = 'E' + eOnly[1].replace(/\s+/g, '');
      else if (/全\s*\d+\s*集|全集|complete/i.test(text)) episode = '全集';
    }
    const seBadge = [season, episode].filter(Boolean).join(' ');

    // Resolution
    let resolution = '';
    if (/\b2160p\b|4K|UHD/i.test(text)) resolution = '2160p';
    else if (/\b1080[pi]\b/i.test(text)) resolution = '1080p';
    else if (/\b720p\b/i.test(text)) resolution = '720p';

    // Quality / Source / Dynamic Range
    const qualities = [];
    if (/REMUX/i.test(text)) qualities.push('REMUX');
    if (/WEB-?DL|WEB\.DL/i.test(text)) qualities.push('WEB-DL');
    else if (/Blu-?Ray|BDRip|原盘/i.test(text)) qualities.push('BluRay');
    else if (/HDTV/i.test(text)) qualities.push('HDTV');
    if (/HDR10\+/i.test(text)) qualities.push('HDR10+');
    else if (/HDR10\b/i.test(text)) qualities.push('HDR10');
    else if (/\bHDR\b/i.test(text)) qualities.push('HDR');
    if (/\b(?:DoVi|DV|Dolby[\s.]*Vision)\b|杜比视界/i.test(text)) qualities.push('杜比视界');

    // Video Codec
    const codecs = [];
    if (/[Hx]\.?265|HEVC/i.test(text)) codecs.push('H.265');
    else if (/[Hx]\.?264|AVC/i.test(text)) codecs.push('H.264');
    else if (/\bAV1\b/i.test(text)) codecs.push('AV1');
    if (/10bit/i.test(text)) codecs.push('10bit');

    // Release Group / Team
    let team = '';
    const teamMatch = title.match(/-([A-Za-z0-9@]{2,18})(?:\s|$|\[)/);
    if (teamMatch && !/^(DL|Ray|bit|264|265|AAC|DDP|DTS|HDR|SDR|1080p|2160p|720p)$/i.test(teamMatch[1])) {
      team = teamMatch[1];
    }

    // Features
    const features = [];
    if (/官方|官种|官组/i.test(sub)) features.push('官方');
    if (/国语|国配|普通话/i.test(sub)) features.push('国语');
    if (/粤语/i.test(sub)) features.push('粤语');
    if (/中字|简繁|双字|中英|中文/i.test(sub)) features.push('中字');
    if (/Atmos|杜比全景声/i.test(text)) features.push('Atmos');
    if (/无水印|去水印/i.test(sub)) features.push('无水印');

    // Display main title (prefer searched Chinese title or clean subtitle prefix)
    let displayTitle = searchKeyword || '';
    if (!displayTitle) {
      displayTitle = sub.split(/[/|｜\[]/)[0]?.trim() || title;
    }

    const promoKey = it.promo || '普通';
    return {
      ...it,
      _siteShort: shortSiteName(it.site_name),
      _season: season,
      _episode: episode,
      _seBadge: seBadge,
      _resolution: resolution,
      _qualities: qualities,
      _codecs: codecs,
      _team: team,
      _features: features,
      _promoKey: promoKey,
      _displayTitle: displayTitle,
      _relTime: relTimeText(it.publish_time),
    };
  }

  function resetSearchFilters() {
    Object.values(state.searchFilters).forEach(set => set.clear());
    state.openFilterPop = '';
    renderPTSearchView();
  }

  function toggleFilterPop(key, evt) {
    if (evt) evt.stopPropagation();
    state.openFilterPop = state.openFilterPop === key ? '' : key;
    renderPTSearchView();
  }

  function toggleFilterValue(key, val, evt) {
    if (evt) evt.stopPropagation();
    const set = state.searchFilters[key];
    if (!set) return;
    if (set.has(val)) set.delete(val);
    else set.add(val);
    renderPTSearchView();
  }

  function setSearchSort(val) {
    state.searchSort = val || 'default';
    renderPTSearchView();
  }

  function setSearchView(mode) {
    state.searchView = mode === 'table' ? 'table' : 'card';
    renderPTSearchView();
  }

  function getFilteredAndSortedItems() {
    const f = state.searchFilters;
    let list = state.searchItems.filter(it => {
      if (f.site.size && !f.site.has(it._siteShort)) return false;
      if (f.season.size && !f.season.has(it._season)) return false;
      if (f.episode.size && !f.episode.has(it._episode)) return false;
      if (f.promo.size && !f.promo.has(it._promoKey)) return false;
      if (f.resolution.size && !f.resolution.has(it._resolution)) return false;
      if (f.team.size && !f.team.has(it._team)) return false;
      if (f.codec.size && !it._codecs.some(c => f.codec.has(c))) return false;
      if (f.quality.size && !it._qualities.some(q => f.quality.has(q))) return false;
      if (f.feature.size && !it._features.some(ft => f.feature.has(ft))) return false;
      return true;
    });

    const promoWeight = p => ({ '2xFree': 5, 'Free': 4, '2x50%': 3, '50%': 2, '30%': 2, '2x': 1 }[p] || 0);
    if (state.searchSort === 'seeders') {
      list = [...list].sort((a, b) => (b.seeders || 0) - (a.seeders || 0));
    } else if (state.searchSort === 'size_desc') {
      list = [...list].sort((a, b) => (b.size_bytes || 0) - (a.size_bytes || 0));
    } else if (state.searchSort === 'size_asc') {
      list = [...list].sort((a, b) => (a.size_bytes || 0) - (b.size_bytes || 0));
    } else if (state.searchSort === 'time_desc') {
      list = [...list].sort((a, b) => String(b.publish_time || '').localeCompare(String(a.publish_time || '')));
    } else if (state.searchSort === 'promo') {
      list = [...list].sort((a, b) => promoWeight(b.promo) - promoWeight(a.promo) || (b.seeders || 0) - (a.seeders || 0));
    }
    return list;
  }

  function collectFilterFacets(items) {
    const countMap = (getter) => {
      const m = new Map();
      items.forEach(it => {
        const vals = getter(it);
        (Array.isArray(vals) ? vals : [vals]).forEach(v => {
          if (!v) return;
          m.set(v, (m.get(v) || 0) + 1);
        });
      });
      return [...m.entries()].sort((a, b) => b[1] - a[1]);
    };
    return {
      site: countMap(x => x._siteShort),
      season: countMap(x => x._season),
      episode: countMap(x => x._episode),
      promo: countMap(x => x._promoKey),
      codec: countMap(x => x._codecs),
      quality: countMap(x => x._qualities),
      resolution: countMap(x => x._resolution),
      team: countMap(x => x._team),
      feature: countMap(x => x._features),
    };
  }

  function promoRibbonHTML(promo) {
    if (!promo) return '';
    const cls = promo === '2xFree' ? 'pt-promo-2xfree'
      : promo === 'Free' ? 'pt-promo-free'
      : promo === '50%' || promo === '2x50%' ? 'pt-promo-50'
      : promo === '30%' ? 'pt-promo-30'
      : 'pt-promo-2x';
    return `<span class="pt-promo-ribbon ${cls}">${esc(promo)}</span>`;
  }

  function renderPTSearchView() {
    const box = $('ptQuickSearchResult');
    if (!box) return;
    box.classList.remove('hidden');

    const keyword = state.lastPickedKeyword || state.searchQuery || '';
    const allItems = state.searchItems || [];
    const filtered = getFilteredAndSortedItems();
    const facets = collectFilterFacets(allItems);
    const activeFilterCount = Object.values(state.searchFilters).reduce((acc, s) => acc + s.size, 0);

    const errs = state.searchErrors || {};
    const errKeys = Object.keys(errs);
    const errBanner = errKeys.length
      ? `<div style="font-size:12px;color:var(--orange);background:var(--warn-soft);border:1px solid rgba(245,158,11,.35);padding:7px 11px;border-radius:9px;margin-bottom:10px;">⚠ 部分站点搜索失败：${errKeys.map(k => `${esc(k)} (${esc(errs[k])})`).join('；')}</div>`
      : '';

    const topBar = `<div style="display:flex;align-items:center;justify-content:space-between;gap:8px;flex-wrap:wrap;margin-bottom:10px;">
      <div style="font-size:14px;font-weight:700;color:var(--text);">
        🎯 「${esc(keyword)}」<span style="font-size:12px;font-weight:500;color:var(--muted);margin-left:6px;">已选 ${state.lastPickedSiteCount} 个站点${state.lastPickedOnlyFree ? ' · 仅Free' : ''}</span>
      </div>
      <div style="display:flex;gap:6px;align-items:center;flex-wrap:wrap;">
        ${state.searchCatalog.length ? `<button type="button" class="btn btn-default" style="padding:4px 10px;font-size:12px;" onclick="ptManager.backToPosters()">← 返回影片列表</button>` : ''}
        <button type="button" class="btn btn-default" style="padding:4px 10px;font-size:12px;" onclick="ptManager.reopenPicker()">🌐 重新选站</button>
        <div style="display:inline-flex;border:1px solid var(--border-strong);border-radius:999px;overflow:hidden;">
          <button type="button" onclick="ptManager.setSearchView('card')" style="padding:3px 10px;border:none;font-size:11.5px;font-weight:600;cursor:pointer;background:${state.searchView === 'card' ? '#7c3aed' : 'var(--surface)'};color:${state.searchView === 'card' ? '#fff' : 'var(--text-2)'};">▦ 卡片</button>
          <button type="button" onclick="ptManager.setSearchView('table')" style="padding:3px 10px;border:none;font-size:11.5px;font-weight:600;cursor:pointer;background:${state.searchView === 'table' ? '#7c3aed' : 'var(--surface)'};color:${state.searchView === 'table' ? '#fff' : 'var(--text-2)'};">☰ 列表</button>
        </div>
      </div>
    </div>`;

    const filterDefs = [
      ['site', '🌐 站点'],
      ['season', '📺 季'],
      ['episode', '🎬 集'],
      ['promo', '🏷️ 促销状态'],
      ['codec', '🎞️ 视频编码'],
      ['quality', '💎 质量'],
      ['resolution', '📐 分辨率'],
      ['team', '👥 制作组'],
      ['feature', '✨ 特征标签'],
    ];

    const filterBar = `<div class="pt-filter-bar" onclick="event.stopPropagation()">
      <span class="pt-count-pill">🔍 ${filtered.length}${filtered.length !== allItems.length ? ' / ' + allItems.length : ''} 个资源</span>
      <select class="pt-sort-select" onchange="ptManager.setSearchSort(this.value)">
        <option value="default" ${state.searchSort === 'default' ? 'selected' : ''}>↕ 默认排序</option>
        <option value="seeders" ${state.searchSort === 'seeders' ? 'selected' : ''}>↑ 做种数最多</option>
        <option value="promo" ${state.searchSort === 'promo' ? 'selected' : ''}>🏷️ 促销优惠优先</option>
        <option value="size_desc" ${state.searchSort === 'size_desc' ? 'selected' : ''}>📦 体积 大→小</option>
        <option value="size_asc" ${state.searchSort === 'size_asc' ? 'selected' : ''}>📦 体积 小→大</option>
        <option value="time_desc" ${state.searchSort === 'time_desc' ? 'selected' : ''}>🕒 最新发布优先</option>
      </select>
      ${filterDefs.map(([key, label]) => {
        const opts = facets[key] || [];
        if (!opts.length) return '';
        const sel = state.searchFilters[key];
        const isOpen = state.openFilterPop === key;
        return `<div class="pt-filter-wrap">
          <button type="button" class="pt-filter-pill ${sel.size ? 'active' : ''}" onclick="ptManager.toggleFilterPop('${key}',event)">
            ${label}${sel.size ? ` (${sel.size})` : ''} ▾
          </button>
          ${isOpen ? `<div class="pt-filter-pop">
            <div style="display:flex;justify-content:space-between;align-items:center;margin-bottom:8px;font-size:12px;font-weight:700;color:var(--text);">
              <span>${label}</span>
              ${sel.size ? `<a style="color:var(--danger);cursor:pointer;font-weight:500;" onclick="ptManager.clearFilterKey('${key}',event)">清除</a>` : ''}
            </div>
            <div class="pt-filter-pop-grid">
              ${opts.slice(0, 40).map(([val, cnt]) => `<button type="button" class="pt-opt-chip ${sel.has(val) ? 'selected' : ''}" data-fk="${key}" data-fv="${esc(val)}">${esc(val)} <span style="opacity:.75;">${cnt}</span></button>`).join('')}
            </div>
          </div>` : ''}
        </div>`;
      }).join('')}
      ${activeFilterCount > 0 ? `<button type="button" onclick="ptManager.resetSearchFilters()" style="padding:4px 10px;border-radius:999px;border:none;background:var(--danger-soft);color:var(--danger);font-size:11.5px;font-weight:700;cursor:pointer;">✕ 清空筛选 (${activeFilterCount})</button>` : ''}
    </div>`;

    if (!allItems.length) {
      box.innerHTML = topBar + errBanner + `<div style="padding:24px;color:var(--muted);text-align:center;">在已选的 ${state.lastPickedSiteCount} 个 PT 站点中未找到「${esc(keyword)}」相关种子</div>`;
      return;
    }

    let bodyHTML = '';
    if (!filtered.length) {
      bodyHTML = `<div style="padding:26px;color:var(--muted);text-align:center;">当前筛选条件下无匹配种子，点击上方「清空筛选」查看全部 ${allItems.length} 条资源。</div>`;
    } else if (state.searchView === 'card') {
      bodyHTML = `<div class="pt-card-grid">${filtered.map((it, idx) => {
        const pushed = state.pushedSet.has(it.download_url);
        const tags = [
          ...it._qualities.map(q => `<span class="pt-tag pt-tag-src">${esc(q)}</span>`),
          it._resolution ? `<span class="pt-tag pt-tag-res">${esc(it._resolution)}</span>` : '',
          ...it._codecs.map(c => `<span class="pt-tag pt-tag-codec">${esc(c)}</span>`),
          it._team ? `<span class="pt-tag pt-tag-team">${esc(it._team)}</span>` : '',
          ...it._features.map(ft => `<span class="pt-tag pt-tag-feat">${esc(ft)}</span>`),
        ].filter(Boolean).join('');

        return `<article class="pt-torrent-card">
          ${promoRibbonHTML(it.promo)}
          <div class="pt-card-head">
            <span class="pt-card-main-title" title="${esc(it._displayTitle)}">${esc(it._displayTitle)}</span>
            ${it._seBadge ? `<span class="pt-se-badge">${esc(it._seBadge)}</span>` : ''}
          </div>
          <div class="pt-card-site-row">
            <span class="pt-site-chip"><span class="pt-site-dot"></span>${esc(it._siteShort)}</span>
            <span class="pt-peers">
              <span class="pt-peers-up">↑ ${it.seeders || 0}</span>
              <span class="pt-peers-dn">↓ ${it.leechers || 0}</span>
            </span>
          </div>
          <div class="pt-card-raw" title="${esc(it.title)}">${esc(it.title)}</div>
          ${it.subtitle ? `<div class="pt-card-sub" title="${esc(it.subtitle)}">${esc(it.subtitle)}</div>` : ''}
          ${(it._relTime || it.promo_remain) ? `<div class="pt-card-time" style="justify-content:space-between;flex-wrap:wrap;">
            <span>${it._relTime ? '🕒 ' + esc(it._relTime) : ''}</span>
            ${it.promo_remain ? `<span title="${esc(it.promo_end_time ? '截止时间：' + it.promo_end_time : '促销有效时间')}" style="padding:1px 6px;border-radius:999px;font-weight:700;font-size:10.5px;background:${it.promo === 'Free' || it.promo === '2xFree' ? 'var(--success-soft)' : 'var(--warn-soft)'};color:${it.promo === 'Free' || it.promo === '2xFree' ? 'var(--success)' : 'var(--orange)'};">⏳ ${esc(it.promo_remain)}</span>` : ''}
          </div>` : ''}
          ${tags ? `<div class="pt-tag-row">${tags}</div>` : ''}
          <div class="pt-card-foot">
            <button type="button" class="btn ${pushed ? 'btn-default' : 'btn-primary'}" style="padding:4px 12px;font-size:12px;border-radius:999px;" data-pt-push="${idx}" ${pushed ? 'disabled' : ''}>${pushed ? '已推 qB ✓' : '⬇️ 推送 qB'}</button>
            <div style="display:flex;align-items:center;gap:6px;">
              <span class="pt-size-pill">${esc(it.size_text || fmtBytes(it.size_bytes))}</span>
              ${it.details_url ? `<a class="pt-info-link" href="${esc(it.details_url)}" target="_blank" rel="noopener" title="打开原站种子详情页">i</a>` : ''}
            </div>
          </div>
        </article>`;
      }).join('')}</div>`;
    } else {
      bodyHTML = `<div style="overflow-x:auto;"><table class="ne-table">
        <thead><tr><th>站点 / 优惠</th><th>种子标题</th><th>大小</th><th>做种/下载</th><th style="text-align:right;">操作</th></tr></thead>
        <tbody>${filtered.map((it, idx) => {
          const pushed = state.pushedSet.has(it.download_url);
          return `<tr>
          <td style="white-space:nowrap;">
            <div style="font-weight:600;font-size:12.5px;">${esc(it.site_name)}</div>
            ${it.promo ? `<span style="display:inline-block;margin-top:2px;padding:1px 6px;border-radius:999px;font-size:10.5px;font-weight:700;background:var(--success-soft);color:var(--success);">${esc(it.promo)}</span>` : ''}
          </td>
          <td>
            <div style="font-weight:600;font-size:12.5px;color:var(--text);">${esc(it.title)}</div>
            ${it.subtitle ? `<div style="font-size:11.5px;color:var(--muted);margin-top:2px;">${esc(it.subtitle)}</div>` : ''}
          </td>
          <td style="white-space:nowrap;font-size:12px;">${esc(it.size_text || fmtBytes(it.size_bytes))}</td>
          <td style="white-space:nowrap;font-size:12px;"><span style="color:#059669;font-weight:600;">↑${it.seeders || 0}</span> / <span style="color:#64748b;">↓${it.leechers || 0}</span></td>
          <td style="white-space:nowrap;text-align:right;">
            ${it.details_url ? `<a class="btn btn-default" style="padding:4px 8px;font-size:11.5px;text-decoration:none;" href="${esc(it.details_url)}" target="_blank" rel="noopener">详情</a>` : ''}
            <button type="button" class="btn btn-primary" style="padding:4px 10px;font-size:11.5px;" data-pt-push="${idx}" ${pushed ? 'disabled' : ''}>${pushed ? '已推 qB ✓' : '⬇️ 推 qB'}</button>
          </td>
        </tr>`;
        }).join('')}</tbody></table></div>`;
    }

    box.innerHTML = topBar + errBanner + filterBar + bodyHTML;

    // Bind filter option clicks safely via dataset (quote-safe!)
    box.querySelectorAll('.pt-opt-chip[data-fk]').forEach(chip => {
      chip.addEventListener('click', evt => toggleFilterValue(chip.dataset.fk, chip.dataset.fv, evt));
    });

    // Bind push-to-qB buttons
    box.querySelectorAll('[data-pt-push]').forEach(btn => {
      btn.addEventListener('click', async () => {
        const it = filtered[Number(btn.dataset.ptPush)];
        if (!it) return;
        btn.disabled = true;
        btn.textContent = '推送中…';
        try {
          await api('/api/pt/downloads', {
            method: 'POST',
            body: JSON.stringify({
              site_id: it.site_id,
              site_name: it.site_name,
              title: it.title,
              download_url: it.download_url,
              size_bytes: it.size_bytes,
            }),
          });
          state.pushedSet.add(it.download_url);
          btn.textContent = '已推 qB ✓';
          btn.className = 'btn btn-default';
          toast(`已推送「${it.title}」到 qBittorrent，下载后将自动上传 115 并整理入库`);
          await loadDownloads(false);
        } catch (e) {
          btn.disabled = false;
          btn.textContent = state.searchView === 'card' ? '⬇️ 推送 qB' : '⬇️ 推 qB';
          toast('推送失败: ' + e.message);
        }
      });
    });
  }

  function clearFilterKey(key, evt) {
    if (evt) evt.stopPropagation();
    state.searchFilters[key]?.clear();
    renderPTSearchView();
  }

  document.addEventListener('click', () => {
    if (state.openFilterPop) {
      state.openFilterPop = '';
      renderPTSearchView();
    }
  });

  async function runPTSearch(keyword, siteIds, onlyFree, mediaItem) {
    state.lastPickedKeyword = keyword;
    state.lastPickedSiteCount = siteIds.length;
    state.lastPickedOnlyFree = Boolean(onlyFree);
    Object.values(state.searchFilters).forEach(s => s.clear());
    state.openFilterPop = '';
    state.searchSort = 'default';

    const box = $('ptQuickSearchResult');
    if (box) {
      box.classList.remove('hidden');
      box.innerHTML = `<div style="padding:22px;color:var(--muted);text-align:center;">正在向已选择的 ${siteIds.length} 个 PT 站点并发搜索「${esc(keyword)}」…</div>`;
    }
    try {
      const qs = new URLSearchParams({ q: keyword, site_ids: siteIds.join(',') });
      if (onlyFree) qs.set('only_free', '1');
      const res = await api('/api/pt/search?' + qs.toString());
      const rawItems = res.items || [];
      state.searchItems = rawItems.map(it => parseTorrentMeta(it, mediaItem?.title || keyword));
      state.searchErrors = res.errors || {};
      renderPTSearchView();
    } catch (e) {
      if (box) box.innerHTML = `<div style="padding:14px;color:#dc2626;">搜索失败: ${esc(e.message)}</div>`;
    }
  }

  function backToPosters() {
    renderPosterCandidates(state.searchQuery, state.searchCatalog);
  }

  function reopenPicker() {
    const keyword = state.lastPickedKeyword || state.searchQuery || '';
    if (!keyword) return;
    openSitePicker({
      keyword,
      subtitle: keyword,
      onConfirm: (siteIds, onlyFree) => runPTSearch(keyword, siteIds, onlyFree, null),
    });
  }

  async function retryUpload(id, forceReal = false) {
    if (forceReal && !confirm('确定跳过秒传等待，立即走真实上传到 115 吗？（会消耗本地上行宽带）')) return;
    try {
      const res = await api(`/api/pt/downloads/${id}/upload${forceReal ? '?force_real=1' : ''}`, { method: 'POST' });
      toast(res.message || (forceReal ? '已放行真实上传并加入 115 上传队列' : '已重新加入 115 秒传队列'));
      await loadDownloads(false);
    } catch (e) {
      toast('操作失败: ' + e.message);
    }
  }

  async function transferToTR(id) {
    try {
      const res = await api(`/api/pt/downloads/${id}/transfer-tr`, { method: 'POST' });
      toast(res.message || '已加入 Transmission 转种校验队列');
      await loadDownloads(false);
    } catch (e) {
      toast('转种到 TR 失败: ' + e.message);
    }
  }

  async function cleanupJob(id) {
    const job = state.jobs.find(j => j.id === id);
    const title = job?.title || `#${id}`;
    const clientName = job?.seeding_client === 'tr' ? 'Transmission' : 'qBittorrent';
    if (!confirm(`确定从 ${clientName} 删除种子「${title}」并同时删除 NAS 本地下载文件吗？\n（请确认该文件已成功上传到 115 且保种时长已满足站点要求）`)) return;
    try {
      await api(`/api/pt/downloads/${id}/cleanup`, {
        method: 'POST',
        body: JSON.stringify({ delete_files: true }),
      });
      toast(`已从 ${clientName} 清理种子与本地文件`);
      await loadDownloads(false);
    } catch (e) {
      toast('清理失败: ' + e.message);
    }
  }

  let editingSeedJobId = 0;

  function openSeedHoursModal(id) {
    const job = state.jobs.find(x => x.id === id);
    if (!job) return;
    editingSeedJobId = id;
    if ($('ptSeedHoursJobTitle')) $('ptSeedHoursJobTitle').textContent = `${job.title}（${job.site_name || 'PT'}）`;
    if ($('ptSeedHoursInput')) $('ptSeedHoursInput').value = String(job.min_seed_hours ?? 24);
    if (typeof openModal === 'function') openModal('ptSeedHoursModal');
    else $('ptSeedHoursModal')?.classList.remove('hidden');
  }

  function pickSeedPreset(hours) {
    if ($('ptSeedHoursInput')) $('ptSeedHoursInput').value = String(hours);
    saveJobSeedHours();
  }

  async function saveJobSeedHours() {
    if (!editingSeedJobId) return;
    const raw = parseInt($('ptSeedHoursInput')?.value || '24', 10);
    const hours = Number.isNaN(raw) ? 24 : raw;
    try {
      await api(`/api/pt/downloads/${editingSeedJobId}/seed-hours`, {
        method: 'PATCH',
        body: JSON.stringify({ min_seed_hours: hours }),
      });
      if (typeof closeModal === 'function') closeModal('ptSeedHoursModal');
      else $('ptSeedHoursModal')?.classList.add('hidden');
      toast(hours < 0 ? '已设为 ♾️ 永久保种（不会自动删种）' : `已将该资源保种时长设为 ${hours} 小时`);
      await loadDownloads(false);
    } catch (e) {
      toast('修改保种时长失败: ' + e.message);
    }
  }

  async function removeJob(id) {
    try {
      await api(`/api/pt/downloads/${id}`, { method: 'DELETE' });
      await loadDownloads(false);
    } catch (e) {
      toast('删除记录失败: ' + e.message);
    }
  }

  // --- Config ---
  async function loadConfig() {
    const [cfg, accounts] = await Promise.all([
      api('/api/pt/config').catch(() => null),
      api('/api/accounts').catch(() => []),
    ]);
    if (!cfg) return;
    state.config = cfg;

    $('ptCfgCCUrl').value = cfg.cookiecloud_url || 'http://192.168.1.100:8088';
    $('ptCfgCCUuid').value = cfg.cookiecloud_uuid || '';
    $('ptCfgCCPass').value = '';
    $('ptCfgCCPass').placeholder = cfg.has_cookiecloud_password ? '已保存加密密码（留空保持不变）' : 'CookieCloud 端对端加密密码';
    $('ptCfgCCAuto').checked = Boolean(cfg.cookiecloud_auto_sync);
    $('ptCfgCCInterval').value = String(cfg.cookiecloud_interval_min || 360);
    if ($('ptCookieSyncStatus')) $('ptCookieSyncStatus').textContent = cfg.last_cookie_sync_msg || '尚未同步';

    $('ptCfgCheckinCron').checked = Boolean(cfg.checkin_cron_enabled);
    $('ptCfgCheckinTime').value = cfg.checkin_time || '08:15';
    if ($('ptCfgCheckinRand')) $('ptCfgCheckinRand').value = String(cfg.checkin_random_minutes ?? 60);
    if ($('ptCfgCheckinAutoPause')) $('ptCfgCheckinAutoPause').value = String(cfg.checkin_auto_pause_failures ?? 2);
    if ($('ptCfgTodayTarget')) {
      $('ptCfgTodayTarget').textContent = cfg.checkin_today_target ? `今日随机计划：${cfg.checkin_today_target}` : '';
    }

    $('ptCfgQBUrl').value = cfg.qb_url || 'http://192.168.1.100:8091';
    $('ptCfgQBUser').value = cfg.qb_username || 'admin';
    $('ptCfgQBPass').value = '';
    $('ptCfgQBPass').placeholder = cfg.has_qb_password ? '已保存加密密码（留空保持不变）' : 'qBittorrent WebUI 密码';
    $('ptCfgQBCat').value = cfg.qb_category || 'skystrm';
    $('ptCfgQBSavePath').value = cfg.qb_save_path || '/downloads';

    if ($('ptCfgTREnabled')) $('ptCfgTREnabled').checked = Boolean(cfg.tr_enabled);
    if ($('ptCfgTRUrl')) $('ptCfgTRUrl').value = cfg.tr_url || 'http://192.168.1.100:9091';
    if ($('ptCfgTRUser')) $('ptCfgTRUser').value = cfg.tr_username || '';
    if ($('ptCfgTRPass')) {
      $('ptCfgTRPass').value = '';
      $('ptCfgTRPass').placeholder = cfg.has_tr_password ? '已保存加密密码（留空保持不变）' : 'Transmission RPC 密码';
    }
    if ($('ptCfgTRLabels')) $('ptCfgTRLabels').value = cfg.tr_labels || 'skystrm';
    if ($('ptCfgTRSavePath')) $('ptCfgTRSavePath').value = cfg.tr_save_path || '/downloads';
    if ($('ptCfgAutoTransferTR')) $('ptCfgAutoTransferTR').checked = Boolean(cfg.auto_transfer_to_tr);

    const sel = $('ptCfgUploadAccount');
    if (sel) {
      const list = accounts || [];
      sel.innerHTML = list.length
        ? list.map(a => `<option value="${a.id}">#${a.id} ${esc(a.name)} (${esc(a.mode)})</option>`).join('')
        : `<option value="1">#1 默认 115 账号</option>`;
      sel.value = String(cfg.upload_account_id || 1);
    }
    $('ptCfgTargetCID').value = cfg.upload_target_cid || '';
    if ($('ptCfgTargetPath')) $('ptCfgTargetPath').value = cfg.upload_target_path || '';
    if (cfg.upload_target_path) {
      $('ptCfgTargetDisplay').value = cfg.upload_target_path;
    } else if (cfg.upload_target_cid) {
      $('ptCfgTargetDisplay').value = '正在解析目录路径…';
      const acctID = cfg.upload_account_id || 1;
      api(`/api/sync/browse?account_id=${encodeURIComponent(acctID)}&cid=${encodeURIComponent(cfg.upload_target_cid)}`)
        .then(res => {
          const p = (res && res.path) ? res.path : '';
          if (p && $('ptCfgTargetCID')?.value === cfg.upload_target_cid) {
            if ($('ptCfgTargetPath')) $('ptCfgTargetPath').value = p;
            if ($('ptCfgTargetDisplay')) $('ptCfgTargetDisplay').value = p;
          } else if ($('ptCfgTargetDisplay')) {
            $('ptCfgTargetDisplay').value = cfg.upload_target_cid;
          }
        })
        .catch(() => {
          if ($('ptCfgTargetDisplay') && $('ptCfgTargetCID')?.value === cfg.upload_target_cid) {
            $('ptCfgTargetDisplay').value = cfg.upload_target_cid;
          }
        });
    } else {
      $('ptCfgTargetDisplay').value = '默认跟随「自动整理 → 待整理目录」';
    }
    $('ptCfgAutoUpload').checked = Boolean(cfg.auto_upload_enabled);
    if ($('ptCfgRapidOnly')) $('ptCfgRapidOnly').checked = Boolean(cfg.rapid_only_upload);
    if ($('ptCfgRapidRetryHours')) $('ptCfgRapidRetryHours').value = String(cfg.rapid_retry_interval_hours || 2);
    if ($('ptCfgRapidMaxWaitHours')) $('ptCfgRapidMaxWaitHours').value = String(cfg.rapid_max_wait_hours || 0);
    $('ptCfgAutoOrganize').checked = Boolean(cfg.auto_organize_after_upload);
    $('ptCfgPollSec').value = String(cfg.poll_interval_sec || 60);
    $('ptCfgDefaultSeedHours').value = String(cfg.default_min_seed_hours || 24);
    $('ptCfgAutoDelete').checked = Boolean(cfg.auto_delete_after_seed);
    $('ptCfgDeleteFiles').checked = Boolean(cfg.delete_torrent_files);
  }

  async function saveConfig() {
    const payload = {
      cookiecloud_url: $('ptCfgCCUrl').value.trim(),
      cookiecloud_uuid: $('ptCfgCCUuid').value.trim(),
      cookiecloud_password: $('ptCfgCCPass').value.trim(),
      cookiecloud_auto_sync: $('ptCfgCCAuto').checked,
      cookiecloud_interval_min: parseInt($('ptCfgCCInterval').value || '360', 10) || 360,
      checkin_cron_enabled: $('ptCfgCheckinCron').checked,
      checkin_time: $('ptCfgCheckinTime').value.trim() || '08:15',
      checkin_random_minutes: parseInt($('ptCfgCheckinRand')?.value || '60', 10) || 0,
      checkin_auto_pause_failures: parseInt($('ptCfgCheckinAutoPause')?.value || '2', 10) || 0,
      qb_url: $('ptCfgQBUrl').value.trim(),
      qb_username: $('ptCfgQBUser').value.trim(),
      qb_password: $('ptCfgQBPass').value.trim(),
      qb_category: $('ptCfgQBCat').value.trim() || 'skystrm',
      qb_save_path: $('ptCfgQBSavePath').value.trim() || '/downloads',
      qb_local_path_prefix: '',
      sky_local_path_prefix: '',
      tr_enabled: Boolean($('ptCfgTREnabled')?.checked),
      tr_url: $('ptCfgTRUrl')?.value.trim() || '',
      tr_username: $('ptCfgTRUser')?.value.trim() || '',
      tr_password: $('ptCfgTRPass')?.value.trim() || '',
      tr_labels: $('ptCfgTRLabels')?.value.trim() || 'skystrm',
      tr_save_path: $('ptCfgTRSavePath')?.value.trim() || '/downloads',
      auto_transfer_to_tr: Boolean($('ptCfgAutoTransferTR')?.checked),
      upload_account_id: parseInt($('ptCfgUploadAccount').value || '1', 10) || 1,
      upload_target_cid: $('ptCfgTargetCID').value.trim(),
      upload_target_path: $('ptCfgTargetPath')?.value.trim() || '',
      auto_upload_enabled: $('ptCfgAutoUpload').checked,
      rapid_only_upload: Boolean($('ptCfgRapidOnly')?.checked),
      rapid_retry_interval_hours: parseInt($('ptCfgRapidRetryHours')?.value || '2', 10) || 2,
      rapid_max_wait_hours: Math.max(0, parseInt($('ptCfgRapidMaxWaitHours')?.value || '0', 10) || 0),
      auto_organize_after_upload: $('ptCfgAutoOrganize').checked,
      poll_interval_sec: parseInt($('ptCfgPollSec').value || '60', 10) || 60,
      default_min_seed_hours: parseInt($('ptCfgDefaultSeedHours').value || '24', 10) || 24,
      auto_delete_after_seed: $('ptCfgAutoDelete').checked,
      delete_torrent_files: $('ptCfgDeleteFiles').checked,
    };
    try {
      await api('/api/pt/config', { method: 'PUT', body: JSON.stringify(payload) });
      toast('PT 与 qBittorrent 配置已保存');
      await loadConfig();
      updateDownloaderQuickLinks();
    } catch (e) {
      toast('保存配置失败: ' + e.message);
    }
  }

  async function testQB() {
    const statusEl = $('ptQBTestStatus');
    if (statusEl) statusEl.textContent = '正在测试连接…';
    try {
      const res = await api('/api/pt/qb/test', {
        method: 'POST',
        body: JSON.stringify({
          qb_url: $('ptCfgQBUrl').value.trim(),
          qb_username: $('ptCfgQBUser').value.trim(),
          qb_password: $('ptCfgQBPass').value.trim(),
        }),
      });
      if (statusEl) statusEl.textContent = '✅ ' + (res.message || '连接成功');
      toast(res.message || 'qBittorrent 连接成功');
    } catch (e) {
      if (statusEl) statusEl.textContent = '❌ ' + e.message;
      toast('qBittorrent 连接失败: ' + e.message);
    }
  }

  async function testTR() {
    const statusEl = $('ptTRTestStatus');
    if (statusEl) statusEl.textContent = '正在测试连接…';
    try {
      const res = await api('/api/pt/tr/test', {
        method: 'POST',
        body: JSON.stringify({
          tr_url: $('ptCfgTRUrl')?.value.trim() || '',
          tr_username: $('ptCfgTRUser')?.value.trim() || '',
          tr_password: $('ptCfgTRPass')?.value.trim() || '',
        }),
      });
      if (statusEl) statusEl.textContent = '✅ ' + (res.message || '连接成功');
      toast(res.message || 'Transmission 连接成功');
    } catch (e) {
      if (statusEl) statusEl.textContent = '❌ ' + e.message;
      toast('Transmission 连接失败: ' + e.message);
    }
  }

  function stopAutoPoll() {
    if (state.pollTimer) {
      clearInterval(state.pollTimer);
      state.pollTimer = null;
    }
  }

  function onTab(name) {
    stopAutoPoll();
    if (name === 'pt-search') {
      if (!state.sites.length) loadSites();
    } else if (name === 'pt-sites') {
      loadSites();
    } else if (name === 'pt-downloads') {
      loadDownloads(false);
      state.pollTimer = setInterval(() => {
        if (!document.getElementById('tab-pt-downloads')?.classList.contains('hidden')) {
          loadDownloads(false);
        } else {
          stopAutoPoll();
        }
      }, 15000);
    } else if (name === 'pt-config') {
      loadConfig();
    }
  }

  window.ptManager = {
    onTab,
    loadSites,
    openSiteModal,
    applyPreset,
    syncSiteTypeFields,
    saveSite,
    deleteSite,
    toggleFlag,
    probeOne,
    probeAll,
    checkinOne,
    checkinAll,
    saveCheckinSchedule,
    loginAll,
    syncCookieCloud,
    loadDownloads,
    quickSearch,
    openSitePicker,
    closeSitePicker,
    togglePickerSite,
    togglePickerAll,
    confirmSitePicker,
    selectPosterForSearch,
    openDirectPicker,
    backToPosters,
    reopenPicker,
    toggleFilterPop,
    clearFilterKey,
    resetSearchFilters,
    setSearchSort,
    setSearchView,
    retryUpload,
    transferToTR,
    cleanupJob,
    openSeedHoursModal,
    pickSeedPreset,
    saveJobSeedHours,
    removeJob,
    loadConfig,
    saveConfig,
    testQB,
    testTR,
  };
})();
