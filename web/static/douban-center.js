(() => {
  const dcState = {
    data: null,
    subTab: 'charts', // 'charts' | 'queue' | 'history' | 'settings'
    viewMode: 'carousel', // 'carousel' | 'grid'
    loading: false,
    refreshing: false,
    syncingWish: false,
    subscribingKey: '',
    initialized: false,
  };

  function esc(v) {
    return String(v == null ? '' : v)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function dcToast(msg) {
    if (typeof window.toast === 'function') window.toast(msg);
  }

  function posterProxyURL(raw) {
    if (!raw) return '';
    const tok = (typeof window.token !== 'undefined' && window.token) || localStorage.getItem('skystrm_token') || '';
    return `/api/sy/posters/douban?url=${encodeURIComponent(raw)}&token=${encodeURIComponent(tok)}`;
  }

  function renderStars(rate) {
    const r = Number(rate) || 0;
    const filled = Math.round(r / 2);
    let html = '<span class="dc-stars" aria-label="评分">';
    for (let i = 1; i <= 5; i++) {
      html += `<span class="dc-star ${i <= filled ? 'is-on' : ''}">★</span>`;
    }
    html += `</span><span class="dc-rate-num">${r > 0 ? r.toFixed(1) : '暂无'}</span>`;
    return html;
  }

  function renderStatusPill(status) {
    if (!status) return '';
    const map = {
      subscribed: ['已订阅', 'is-green'],
      observing: ['观察中', 'is-amber'],
      tombstone: ['墓碑拦截', 'is-blue'],
      needs_review: ['待人工', 'is-rose'],
      blacklisted: ['黑名单', 'is-slate'],
    };
    const cfg = map[status];
    if (!cfg) return '';
    return `<span class="dc-status-pill ${cfg[1]}">${cfg[0]}</span>`;
  }

  async function dcApi(path, opts = {}) {
    return await window.api(path, opts);
  }

  async function loadState(autoRefreshIfEmpty = false) {
    dcState.loading = true;
    render();
    try {
      const data = await dcApi('/api/sy/douban-center/state');
      dcState.data = data;
      dcState.loading = false;
      render();
      if (autoRefreshIfEmpty && (!data.snapshot || !data.snapshot.lists || data.snapshot.lists.length === 0)) {
        await refreshCharts(true);
      }
    } catch (e) {
      dcState.loading = false;
      dcToast('加载豆瓣中心失败：' + (e.message || e));
      render();
    }
  }

  async function refreshCharts(silent = false) {
    if (dcState.refreshing) return;
    dcState.refreshing = true;
    render();
    if (!silent) dcToast('正在抓取豆瓣榜单，请稍候…');
    try {
      dcState.data = await dcApi('/api/sy/douban-center/refresh', { method: 'POST' });
      dcToast('豆瓣榜单刷新完成');
    } catch (e) {
      dcToast('刷新榜单失败：' + (e.message || e));
    } finally {
      dcState.refreshing = false;
      render();
    }
  }

  async function syncWish() {
    if (dcState.syncingWish) return;
    dcState.syncingWish = true;
    render();
    try {
      dcState.data = await dcApi('/api/sy/douban-center/wish-sync', { method: 'POST' });
      dcToast(dcState.data.wish_last_status || '想看同步完成');
    } catch (e) {
      dcToast('同步想看失败：' + (e.message || e));
      await loadState(false);
    } finally {
      dcState.syncingWish = false;
      render();
    }
  }

  async function subscribeItem(payload) {
    const key = `${payload.douban_id || payload.title}`;
    if (dcState.subscribingKey) return;
    dcState.subscribingKey = key;
    render();
    try {
      const res = await dcApi('/api/sy/douban-center/subscribe', {
        method: 'POST',
        body: JSON.stringify(payload),
      });
      if (res && res.state) dcState.data = res.state;
      dcToast(res && res.duplicate ? `「${payload.title}」已在订阅列表中` : `已订阅「${payload.title}」并触发资源检索`);
    } catch (e) {
      dcToast('订阅失败：' + (e.message || e));
    } finally {
      dcState.subscribingKey = '';
      render();
    }
  }

  async function removeObserve(key, addNoResub) {
    try {
      dcState.data = await dcApi('/api/sy/douban-center/observe/remove', {
        method: 'POST',
        body: JSON.stringify({ key, add_no_resub: Boolean(addNoResub) }),
      });
      dcToast(addNoResub ? '已忽略并加入不重订' : '已从观察队列移除');
      render();
    } catch (e) {
      dcToast('操作失败：' + (e.message || e));
    }
  }

  async function updateBlacklist(action, keyword) {
    keyword = String(keyword || '').trim();
    if (!keyword) return dcToast('请输入黑名单关键词');
    try {
      dcState.data = await dcApi('/api/sy/douban-center/blacklist', {
        method: 'POST',
        body: JSON.stringify({ action, keyword }),
      });
      dcToast(action === 'remove' ? '已移除黑名单关键词' : '已添加黑名单关键词');
      render();
    } catch (e) {
      dcToast('黑名单更新失败：' + (e.message || e));
    }
  }

  async function clearNoResub(key = '') {
    try {
      dcState.data = await dcApi('/api/sy/douban-center/no-resub/clear', {
        method: 'POST',
        body: JSON.stringify({ key }),
      });
      dcToast(key ? '已解除不重订限制' : '已清空不重订列表');
      render();
    } catch (e) {
      dcToast('操作失败：' + (e.message || e));
    }
  }

  async function saveSettings(formEl) {
    const s = (dcState.data && dcState.data.settings) || {};
    const lists = (s.lists || []).map((cfg, idx) => {
      const enEl = formEl.querySelector(`[name="list_enabled_${idx}"]`);
      const limEl = formEl.querySelector(`[name="list_limit_${idx}"]`);
      return {
        ...cfg,
        enabled: enEl ? enEl.checked : cfg.enabled,
        limit: limEl ? Math.max(5, Math.min(60, parseInt(limEl.value, 10) || cfg.limit)) : cfg.limit,
      };
    });
    const regionsRaw = (formEl.querySelector('[name="regions"]')?.value || '').trim();
    const regions = regionsRaw ? regionsRaw.split(/[,，、\s]+/).map(x => x.trim()).filter(Boolean) : [];
    const payload = {
      auto_refresh: Boolean(formEl.querySelector('[name="auto_refresh"]')?.checked),
      refresh_interval_hours: parseInt(formEl.querySelector('[name="refresh_interval_hours"]')?.value, 10) || 6,
      wish_sync_enabled: Boolean(formEl.querySelector('[name="wish_sync_enabled"]')?.checked),
      manual_cookie: (formEl.querySelector('[name="manual_cookie"]')?.value || '').trim(),
      clear_cookie: Boolean(formEl.querySelector('[name="clear_cookie"]')?.checked),
      observe_period_hours: parseInt(formEl.querySelector('[name="observe_period_hours"]')?.value, 10) || 0,
      auto_subscribe: Boolean(formEl.querySelector('[name="auto_subscribe"]')?.checked),
      min_rating: parseFloat(formEl.querySelector('[name="min_rating"]')?.value) || 0,
      min_year: parseInt(formEl.querySelector('[name="min_year"]')?.value, 10) || 0,
      regions,
      lists,
    };
    try {
      dcState.data = await dcApi('/api/sy/douban-center/settings', {
        method: 'PUT',
        body: JSON.stringify(payload),
      });
      dcToast('豆瓣中心设置已保存');
      render();
    } catch (e) {
      dcToast('保存设置失败：' + (e.message || e));
    }
  }

  function renderPosterCard(item, chartName) {
    const rankCls = item.rank <= 3 ? 'is-top' : '';
    const subKey = `${item.id || item.title}`;
    const isBusy = dcState.subscribingKey === subKey;
    const isSub = item.status === 'subscribed';
    const imgURL = posterProxyURL(item.poster);
    const metaHTML = item.want > 0
      ? `<div class="dc-meta-heat">热度 ${esc(item.want)}</div>`
      : `<div class="dc-meta-rate">${renderStars(item.rate)}</div>`;

    return `
      <article class="dc-card">
        <div class="dc-poster-wrap">
          ${imgURL
            ? `<img class="dc-poster-img" src="${esc(imgURL)}" alt="${esc(item.title)}" loading="lazy" onerror="this.style.display='none';this.nextElementSibling.style.display='flex';" /><div class="dc-poster-fallback" style="display:none;">海报不可用</div>`
            : `<div class="dc-poster-fallback">海报不可用</div>`}
          <span class="dc-rank ${rankCls}">${item.rank}</span>
          ${renderStatusPill(item.status)}
        </div>
        <div class="dc-card-body">
          <div class="dc-card-title" title="${esc(item.title)}">${esc(item.title)}</div>
          ${metaHTML}
          <div class="dc-card-actions">
            <button type="button" class="dc-btn-sub ${isSub ? 'is-done' : ''}" data-dc-sub="1"
              data-id="${esc(item.id)}" data-title="${esc(item.title)}" data-kind="${esc(item.kind || 'movie')}"
              data-year="${esc(item.year || 0)}" data-source="${esc(chartName || item.chart_name || '豆瓣榜单')}"
              ${isSub || isBusy ? 'disabled' : ''}>
              ${isBusy ? '处理中…' : (isSub ? '✓ 已订阅' : '订阅')}
            </button>
            <a class="dc-btn-ext" href="${esc(item.url || ('https://movie.douban.com/subject/' + item.id + '/'))}" target="_blank" rel="noopener noreferrer">↗ 豆瓣</a>
          </div>
        </div>
      </article>
    `;
  }

  function renderChartsTab(data) {
    const snap = data.snapshot || {};
    const lists = snap.lists || [];
    const updatedAt = snap.updated_at || '尚未抓取';
    if (!lists.length) {
      return `
        <div class="dc-section-head">
          <div>
            <h3>榜单与海报墙</h3>
            <p class="dc-muted">快照时间：${esc(updatedAt)}。海报经后端代理带豆瓣 Referer 与镜像回退获取。</p>
          </div>
        </div>
        <div class="dc-empty-box">
          <p>暂无榜单快照，点击上方「刷新榜单」立即抓取豆瓣 5 大榜单。</p>
          <button type="button" class="dc-btn-primary" onclick="window.doubanCenter.refresh()">↻ 立即抓取豆瓣榜单</button>
        </div>
      `;
    }
    const chartsHTML = lists.map((chart, idx) => {
      const items = chart.items || [];
      const trackId = `dcTrack_${idx}`;
      return `
        <section class="dc-chart-card">
          <div class="dc-chart-head">
            <div>
              <h4>${esc(chart.name)}</h4>
              <p class="dc-muted">${esc(chart.subtitle || '')} · ${items.length} 条${chart.error ? ` <span class="dc-err-inline">(${esc(chart.error)})</span>` : ''}</p>
            </div>
            ${dcState.viewMode === 'carousel' ? `
              <div class="dc-arrows">
                <button type="button" class="dc-arrow-btn" onclick="window.doubanCenter.scrollTrack('${trackId}', -1)" aria-label="向左滚动">‹</button>
                <button type="button" class="dc-arrow-btn" onclick="window.doubanCenter.scrollTrack('${trackId}', 1)" aria-label="向右滚动">›</button>
              </div>
            ` : ''}
          </div>
          <div class="dc-track ${dcState.viewMode === 'grid' ? 'is-grid' : 'is-carousel'}" id="${trackId}">
            ${items.length ? items.map(it => renderPosterCard(it, chart.name)).join('') : '<div class="dc-muted" style="padding:18px 0;">暂无条目</div>'}
          </div>
        </section>
      `;
    }).join('');

    return `
      <div class="dc-section-head">
        <div>
          <h3>榜单与海报墙</h3>
          <p class="dc-muted">快照时间：${esc(updatedAt)}。海报经后端 HTTP 带豆瓣 Referer 获取。</p>
        </div>
        <div class="dc-view-toggle">
          <button type="button" class="${dcState.viewMode === 'carousel' ? 'active' : ''}" onclick="window.doubanCenter.setView('carousel')">▤ 轮播</button>
          <button type="button" class="${dcState.viewMode === 'grid' ? 'active' : ''}" onclick="window.doubanCenter.setView('grid')">▦ 网格</button>
        </div>
      </div>
      <div class="dc-charts-stack">${chartsHTML}</div>
    `;
  }

  function renderQueueTab(data) {
    const queue = data.queue || [];
    const wish = data.wish || [];
    return `
      <div class="dc-two-col">
        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>观察队列 (${queue.length})</h4>
              <p class="dc-muted">榜单新发现的影片先进入观察期，到期后自动或手动转入影视订阅。</p>
            </div>
          </div>
          ${queue.length ? `
            <div class="dc-list">
              ${queue.map(q => `
                <div class="dc-list-row">
                  <div class="dc-list-info">
                    <div class="dc-list-title">${esc(q.title)} <span class="dc-chip">${q.kind === 'tv' ? '剧集' : '电影'}</span> ${q.rate > 0 ? `<span class="dc-chip is-amber">★ ${q.rate.toFixed(1)}</span>` : ''}</div>
                    <div class="dc-muted">来源：${esc(q.source)} · 入队：${esc(q.added_at)} · 到期：${esc(q.due_at)}</div>
                  </div>
                  <div class="dc-list-ops">
                    <button type="button" class="dc-btn-sub" data-dc-sub="1" data-id="${esc(q.douban_id)}" data-title="${esc(q.title)}" data-kind="${esc(q.kind)}" data-year="${esc(q.year || 0)}" data-source="观察队列">订阅</button>
                    <button type="button" class="dc-btn-ghost" onclick="window.doubanCenter.removeObserve('${esc(q.key)}', false)">移除</button>
                    <button type="button" class="dc-btn-danger-soft" onclick="window.doubanCenter.removeObserve('${esc(q.key)}', true)">不重订</button>
                  </div>
                </div>
              `).join('')}
            </div>
          ` : '<div class="dc-empty-inline">当前观察队列为空</div>'}
        </section>

        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>我的想看 (${wish.length})</h4>
              <p class="dc-muted">${data.wish_last_sync ? `上次同步：${esc(data.wish_last_sync)} · ${esc(data.wish_last_status || '')}` : '尚未同步，请在「设置」填入含 dbcl2 的豆瓣 Cookie 后同步。'}</p>
            </div>
            <button type="button" class="dc-btn-ghost" onclick="window.doubanCenter.syncWish()" ${dcState.syncingWish ? 'disabled' : ''}>${dcState.syncingWish ? '同步中…' : '同步想看'}</button>
          </div>
          ${wish.length ? `
            <div class="dc-list">
              ${wish.map(w => `
                <div class="dc-list-row">
                  <div class="dc-list-info">
                    <div class="dc-list-title">${esc(w.title)} <span class="dc-chip">${w.kind === 'tv' ? '剧集' : '电影'}</span> ${w.rate > 0 ? `<span class="dc-chip is-amber">★ ${w.rate.toFixed(1)}</span>` : ''}</div>
                    <div class="dc-muted">${w.marked_at ? `标记时间：${esc(w.marked_at)}` : ''}</div>
                  </div>
                  <div class="dc-list-ops">
                    <button type="button" class="dc-btn-sub ${w.subscribed ? 'is-done' : ''}" data-dc-sub="1" data-id="${esc(w.douban_id)}" data-title="${esc(w.title)}" data-kind="${esc(w.kind)}" data-year="${esc(w.year || 0)}" data-source="我的想看" ${w.subscribed ? 'disabled' : ''}>${w.subscribed ? '✓ 已订阅' : '订阅'}</button>
                    <a class="dc-btn-ext" href="${esc(w.url)}" target="_blank" rel="noopener noreferrer">↗ 豆瓣</a>
                  </div>
                </div>
              `).join('')}
            </div>
          ` : '<div class="dc-empty-inline">暂无想看条目</div>'}
        </section>
      </div>
    `;
  }

  function renderHistoryTab(data) {
    const history = data.history || [];
    const logs = data.logs || [];
    return `
      <div class="dc-two-col">
        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>订阅历史 (${history.length})</h4>
              <p class="dc-muted">通过豆瓣中心触发创建的影视订阅记录。</p>
            </div>
          </div>
          ${history.length ? `
            <div class="dc-list">
              ${history.map(h => `
                <div class="dc-list-row">
                  <div class="dc-list-info">
                    <div class="dc-list-title">${esc(h.title)} <span class="dc-chip">${h.kind === 'tv' ? '剧集' : '电影'}</span> ${h.tmdb_id ? `<span class="dc-chip is-blue">TMDB #${h.tmdb_id}</span>` : ''}</div>
                    <div class="dc-muted">${esc(h.time)} · 来源：${esc(h.source)}</div>
                  </div>
                </div>
              `).join('')}
            </div>
          ` : '<div class="dc-empty-inline">暂无订阅历史</div>'}
        </section>

        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>运行日志 (${logs.length})</h4>
              <p class="dc-muted">最近 200 条抓取、同步与订阅执行日志。</p>
            </div>
          </div>
          ${logs.length ? `
            <div class="dc-log-list">
              ${logs.map(l => `
                <div class="dc-log-row">
                  <span class="dc-log-time">${esc(l.time)}</span>
                  <span class="dc-log-lvl is-${esc(l.level || 'info')}">${esc((l.level || 'info').toUpperCase())}</span>
                  <span class="dc-log-msg">${esc(l.message)}</span>
                </div>
              `).join('')}
            </div>
          ` : '<div class="dc-empty-inline">暂无运行日志</div>'}
        </section>
      </div>
    `;
  }

  function renderSettingsTab(data) {
    const s = data.settings || {};
    const lists = s.lists || [];
    const blacklist = s.blacklist || [];
    const tombstones = data.tombstones || [];
    return `
      <form id="dcSettingsForm" class="dc-settings-grid">
        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>基础与自动订阅规则</h4>
              <p class="dc-muted">配置定时刷新、观察期与豆瓣想看 Cookie。</p>
            </div>
          </div>
          <div class="dc-form-grid">
            <label class="dc-check"><input type="checkbox" name="auto_refresh" ${s.auto_refresh ? 'checked' : ''} /> <span>启用定时自动刷新榜单</span></label>
            <label class="dc-field"><span>刷新间隔（小时）</span><input type="number" min="1" max="72" name="refresh_interval_hours" value="${esc(s.refresh_interval_hours || 6)}" /></label>
            <label class="dc-check"><input type="checkbox" name="auto_subscribe" ${s.auto_subscribe ? 'checked' : ''} /> <span>观察期到期后自动加入影视订阅</span></label>
            <label class="dc-field"><span>观察期时长（小时）</span><input type="number" min="0" max="720" name="observe_period_hours" value="${esc(s.observe_period_hours ?? 24)}" /></label>
            <label class="dc-field"><span>最低评分过滤（0 不限）</span><input type="number" step="0.1" min="0" max="10" name="min_rating" value="${esc(s.min_rating || 0)}" /></label>
            <label class="dc-field"><span>最低年份过滤（0 不限）</span><input type="number" min="0" max="2100" name="min_year" value="${esc(s.min_year || 0)}" /></label>
            <label class="dc-field dc-span-2"><span>地区过滤（逗号分隔，留空不限）</span><input type="text" name="regions" value="${esc((s.regions || []).join(', '))}" placeholder="如：中国大陆, 美国, 日本" /></label>
            <label class="dc-check dc-span-2"><input type="checkbox" name="wish_sync_enabled" ${s.wish_sync_enabled ? 'checked' : ''} /> <span>定时同步豆瓣「我的想看」</span></label>
            <label class="dc-field dc-span-2">
              <span>豆瓣 Cookie（需包含 dbcl2，${s.has_cookie ? '已保存，留空保留原值' : '未配置'}）</span>
              <input type="password" name="manual_cookie" value="" placeholder="${s.has_cookie ? '已保存（留空保持不变）' : '粘贴浏览器豆瓣 Cookie，需含 dbcl2=...'}" autocomplete="off" />
            </label>
            ${s.has_cookie ? '<label class="dc-check dc-span-2"><input type="checkbox" name="clear_cookie" /> <span>清除已保存的豆瓣 Cookie</span></label>' : ''}
          </div>
          <div style="margin-top:16px;">
            <button type="submit" class="dc-btn-primary">💾 保存设置</button>
          </div>
        </section>

        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>榜单开关与抓取条数</h4>
              <p class="dc-muted">自定义启用的豆瓣榜单与单榜条数上限。</p>
            </div>
          </div>
          <div class="dc-list">
            ${lists.map((cfg, idx) => `
              <div class="dc-list-row">
                <label class="dc-check">
                  <input type="checkbox" name="list_enabled_${idx}" ${cfg.enabled ? 'checked' : ''} />
                  <span><b>${esc(cfg.name)}</b> <span class="dc-muted">(${esc(cfg.subtitle)})</span></span>
                </label>
                <div class="dc-limit-box">
                  <span class="dc-muted">条数</span>
                  <input type="number" min="5" max="60" name="list_limit_${idx}" value="${esc(cfg.limit || 20)}" />
                </div>
              </div>
            `).join('')}
          </div>
        </section>
      </form>

      <div class="dc-two-col" style="margin-top:16px;">
        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>黑名单关键词 (${blacklist.length})</h4>
              <p class="dc-muted">片名命中关键词将跳过观察队列与自动订阅。</p>
            </div>
          </div>
          <div class="dc-bl-add">
            <input type="text" id="dcBlacklistInput" placeholder="输入关键词，如：演唱会、纪录片" />
            <button type="button" class="dc-btn-primary" onclick="window.doubanCenter.addBlacklist()">添加</button>
          </div>
          <div class="dc-tags-wrap">
            ${blacklist.length ? blacklist.map(kw => `<span class="dc-bl-tag">${esc(kw)} <button type="button" onclick="window.doubanCenter.removeBlacklist('${esc(kw)}')">×</button></span>`).join('') : '<span class="dc-muted">暂无黑名单关键词</span>'}
          </div>
        </section>

        <section class="dc-panel">
          <div class="dc-panel-head">
            <div>
              <h4>已删除不重订 / 墓碑列表 (${tombstones.length})</h4>
              <p class="dc-muted">已删除订阅或手动忽略的影片，自动订阅会自动跳过。</p>
            </div>
            ${tombstones.length ? '<button type="button" class="dc-btn-danger-soft" onclick="window.doubanCenter.clearNoResub(\'\')">全部清空</button>' : ''}
          </div>
          ${tombstones.length ? `
            <div class="dc-list" style="max-height:240px;overflow-y:auto;">
              ${tombstones.map(t => `
                <div class="dc-list-row">
                  <div class="dc-list-info">
                    <div class="dc-list-title">${esc(t.title)}</div>
                    <div class="dc-muted">${esc(t.removed_at)} · ${esc(t.reason || '自动跳过')}</div>
                  </div>
                  <button type="button" class="dc-btn-ghost" onclick="window.doubanCenter.clearNoResub('${esc(t.key)}')">解除</button>
                </div>
              `).join('')}
            </div>
          ` : '<div class="dc-empty-inline">暂无不重订记录</div>'}
        </section>
      </div>
    `;
  }

  function render() {
    const root = document.getElementById('doubanCenterRoot');
    if (!root) return;
    if (!dcState.data) {
      root.innerHTML = `<div class="dc-empty-box"><p>${dcState.loading ? '正在加载豆瓣中心…' : '暂无数据'}</p></div>`;
      return;
    }
    const d = dcState.data;
    const sum = d.summary || {};
    const stats = d.stats || {};
    const s = d.settings || {};
    const snapTime = (d.snapshot && d.snapshot.updated_at) || '未抓取';
    const histCount = (d.history || []).length + (d.logs || []).length;

    let bodyHTML = '';
    if (dcState.subTab === 'charts') bodyHTML = renderChartsTab(d);
    else if (dcState.subTab === 'queue') bodyHTML = renderQueueTab(d);
    else if (dcState.subTab === 'history') bodyHTML = renderHistoryTab(d);
    else bodyHTML = renderSettingsTab(d);

    root.innerHTML = `
      <div class="dc-hero">
        <div class="dc-hero-top">
          <div class="dc-hero-brand">
            <span class="dc-hero-ico" aria-hidden="true">
              <svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><rect x="3" y="3" width="18" height="18" rx="3"/><line x1="7" y1="8" x2="17" y2="8"/><rect x="7" y="11" width="10" height="5" rx="1"/><line x1="6" y1="19" x2="18" y2="19"/></svg>
            </span>
            <div>
              <h2>豆瓣中心</h2>
              <p>榜单抓取 · 黑名单过滤 · 观察队列 · 我的想看 · 聚合订阅</p>
            </div>
          </div>
          <div class="dc-hero-actions">
            <button type="button" class="dc-btn-primary" onclick="window.doubanCenter.refresh()" ${dcState.refreshing ? 'disabled' : ''}>${dcState.refreshing ? '⏳ 刷新中…' : '↻ 刷新榜单'}</button>
            <button type="button" class="dc-btn-pill" onclick="window.doubanCenter.syncWish()" ${dcState.syncingWish ? 'disabled' : ''}>${dcState.syncingWish ? '同步中…' : '同步想看'}</button>
            <button type="button" class="dc-btn-pill" onclick="window.doubanCenter.reload()">↻ 重读</button>
            <button type="button" class="dc-btn-pill" onclick="window.doubanCenter.setTab('settings')">⚙ 设置</button>
          </div>
        </div>
      </div>

      <div class="dc-kpi-grid">
        <div class="dc-kpi is-blue" onclick="window.doubanCenter.setTab('charts')">
          <div>
            <div class="dc-kpi-label">榜单条目</div>
            <div class="dc-kpi-val">${sum.chart_items || 0}</div>
            <div class="dc-kpi-sub">${sum.chart_count || 0} 个榜单 · ${esc(snapTime)}</div>
          </div>
          <span class="dc-kpi-ico">🎬</span>
        </div>
        <div class="dc-kpi is-amber" onclick="window.doubanCenter.setTab('queue')">
          <div>
            <div class="dc-kpi-label">观察队列</div>
            <div class="dc-kpi-val">${sum.queue_count || 0}</div>
            <div class="dc-kpi-sub">${sum.due_count || 0} 条已到期</div>
          </div>
          <span class="dc-kpi-ico">👁</span>
        </div>
        <div class="dc-kpi is-purple" onclick="window.doubanCenter.setTab('queue')">
          <div>
            <div class="dc-kpi-label">我的想看</div>
            <div class="dc-kpi-val">${sum.wish_count || 0}</div>
            <div class="dc-kpi-sub">${d.wish_last_sync ? `上次同步 ${esc(d.wish_last_sync)}` : '尚未同步'}</div>
          </div>
          <span class="dc-kpi-ico">♡</span>
        </div>
        <div class="dc-kpi is-green" onclick="window.doubanCenter.setTab('history')">
          <div>
            <div class="dc-kpi-label">累计订阅</div>
            <div class="dc-kpi-val">${stats.total_subscribed || 0}</div>
            <div class="dc-kpi-sub">本月 +${stats.month_subscribed || 0} (${esc(stats.month_key || '')})</div>
          </div>
          <span class="dc-kpi-ico">🔔</span>
        </div>
        <div class="dc-kpi is-rose" onclick="window.doubanCenter.setTab('settings')">
          <div>
            <div class="dc-kpi-label">黑名单命中</div>
            <div class="dc-kpi-val">${stats.blacklist_hits || 0}</div>
            <div class="dc-kpi-sub">${(s.blacklist || []).length} 个关键词</div>
          </div>
          <span class="dc-kpi-ico">🛡</span>
        </div>
        <div class="dc-kpi is-slate" onclick="window.doubanCenter.setTab('settings')">
          <div>
            <div class="dc-kpi-label">已删除不重订</div>
            <div class="dc-kpi-val">${sum.no_resub_count || 0}</div>
            <div class="dc-kpi-sub">自动订阅会跳过</div>
          </div>
          <span class="dc-kpi-ico">🗑</span>
        </div>
      </div>

      <div class="dc-subtabs">
        <button type="button" class="dc-subtab ${dcState.subTab === 'charts' ? 'active' : ''}" onclick="window.doubanCenter.setTab('charts')">🎬 榜单 <span>${sum.chart_items || 0}</span></button>
        <button type="button" class="dc-subtab ${dcState.subTab === 'queue' ? 'active' : ''}" onclick="window.doubanCenter.setTab('queue')">📋 队列与想看 <span>${(sum.queue_count || 0) + (sum.wish_count || 0)}</span></button>
        <button type="button" class="dc-subtab ${dcState.subTab === 'history' ? 'active' : ''}" onclick="window.doubanCenter.setTab('history')">🕒 历史与日志 <span>${histCount}</span></button>
        <button type="button" class="dc-subtab ${dcState.subTab === 'settings' ? 'active' : ''}" onclick="window.doubanCenter.setTab('settings')">⚙ 设置 <span>${sum.no_resub_count || 0}</span></button>
      </div>

      <div class="dc-body">${bodyHTML}</div>
    `;

    // Wire subscribe buttons via delegation
    root.querySelectorAll('[data-dc-sub="1"]').forEach(btn => {
      btn.addEventListener('click', () => {
        subscribeItem({
          douban_id: btn.dataset.id || '',
          title: btn.dataset.title || '',
          kind: btn.dataset.kind || 'movie',
          year: parseInt(btn.dataset.year || '0', 10) || 0,
          source: btn.dataset.source || '豆瓣榜单',
        });
      });
    });

    const form = root.querySelector('#dcSettingsForm');
    if (form) {
      form.addEventListener('submit', ev => {
        ev.preventDefault();
        saveSettings(form);
      });
    }
  }

  window.doubanCenter = {
    enter() {
      const first = !dcState.initialized;
      dcState.initialized = true;
      loadState(first);
    },
    reload() { loadState(false); },
    refresh() { refreshCharts(false); },
    syncWish() { syncWish(); },
    setTab(tab) {
      dcState.subTab = tab;
      render();
    },
    setView(mode) {
      dcState.viewMode = mode;
      render();
    },
    scrollTrack(id, dir) {
      const el = document.getElementById(id);
      if (!el) return;
      el.scrollBy({ left: dir * Math.max(320, el.clientWidth * 0.78), behavior: 'smooth' });
    },
    removeObserve(key, addNoResub) { removeObserve(key, addNoResub); },
    addBlacklist() {
      const inp = document.getElementById('dcBlacklistInput');
      if (!inp) return;
      const val = inp.value.trim();
      if (val) updateBlacklist('add', val);
    },
    removeBlacklist(kw) { updateBlacklist('remove', kw); },
    clearNoResub(key) { clearNoResub(key); },
  };
})();
