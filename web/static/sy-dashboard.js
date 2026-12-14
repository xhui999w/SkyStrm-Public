(() => {
  'use strict';
  const el = id => document.getElementById(id);
  const put = (id, value) => { el(id).textContent = value; };
  const number = new Intl.NumberFormat('zh-CN');
  const dateTime = new Intl.DateTimeFormat('zh-CN', { month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false });
  const statusNames = { success: '已完成', failed: '失败', running: '运行中', movie: '电影', tv: '剧集' };
  const taskNames = { full: '全量同步', incremental: '增量同步', share: '115 分享同步' };
  const colors = ['#5be0b8', '#a1baff'];
  const weekday = ['周一', '周二', '周三', '周四', '周五', '周六', '周日'];
  const localDay = d => [d.getFullYear(), d.getMonth() + 1, d.getDate()].map((v, i) => i ? String(v).padStart(2, '0') : v).join('-');
  const dateOf = key => new Date(key + 'T12:00:00');
  function offsetDay(key, delta) {
    const date = dateOf(key);
    date.setDate(date.getDate() + delta);
    return localDay(date);
  }
  const today = () => localDay(new Date());
  const monday = key => offsetDay(key, -(dateOf(key).getDay() + 6) % 7);
  const shortDay = day => day.slice(5).replace('-', '/');
  const formatTime = at => at > 0 ? dateTime.format(at * 1000) : '—';
  const fmt = value => number.format(value);
  const state = {
    day: today(), week: monday(today()), subscriptions: [], trend: [], mode: 'links', range: 7, kind: 'all',
    request: 0, calendarRequest: 0, timer: null, active: false, alone: false, view: "week", edit: 0, chart: null, systemBusy: false,
  };

  function showError(id, message) {
    put(id, message);
    el(id).classList.toggle('hidden', !message);
  }

  function markSegments(id, selected, field) {
    el(id).querySelectorAll('button').forEach(button => {
      button.setAttribute('aria-pressed', String(button.dataset[field] === String(selected)));
    });
  }

  function badge(value) {
    return `<span class="sy-badge" data-status="${esc(value)}">${statusNames[value] || '未分类'}</span>`;
  }

  function thumbnail(url, kind) {
    return `<span class="sy-thumb"><span aria-hidden="true">${kind === 'tv' ? '▣' : '▤'}</span>${syPosterImage(url)}</span>`;
  }

  function renderDashboard(data) {
    for (const [prefix, counts] of [['Links', data.links], ['Archives', data.archives]]) {
      el('sy' + prefix).innerHTML = `${fmt(counts.running)} <span>/ ${fmt(counts.configured)}</span>`;
      put('sy' + prefix + 'Status', counts.running ? `${counts.running} 个任务运行中` : counts.configured ? '当前无任务运行' : '尚未配置任务');
    }
    const library = data.library;
    for (const [field, count] of [['Movie', library.movies], ['Series', library.series], ['Episode', library.episodes]]) {
      put('sy' + field + 'Count', data.library_configured ? fmt(count) : '—');
    }
    put('syLibraryNote', data.library_configured ? (library.unknown ? `SkyStrm 索引 · ${fmt(library.unknown)} 个视频待分类` : '来源于 SkyStrm 同步索引') : '选择同步目录后统计');
    el('syRecentTasks').innerHTML = data.tasks.length ? data.tasks.slice(0, 4).map(task => {
      const detail = task.has_counts ? `新增 ${fmt(task.created)} · 更新 ${fmt(task.updated)}` : '';
      return `<li class="sy-row"><span class="sy-task-mark" data-status="${esc(task.status)}" aria-hidden="true">${task.status === 'failed' ? '!' : task.status === 'running' ? '•' : '✓'}</span><div class="sy-row-copy">
        <span class="sy-row-title">${esc(taskNames[task.kind] || task.kind)}</span><span class="sy-row-detail">${[task.at ? formatTime(task.at) : '', detail].filter(Boolean).join(' · ')}</span>
        </div>${badge(task.status)}</li>`;
    }).join('') : '<li class="sy-empty">暂无同步任务记录</li>';
    const media = data.recent_media.slice(0, 4);
    const recent = el('syRecentMedia');
    recent.innerHTML = media.length ? media.map(item =>
      `<li class="sy-row">${thumbnail(item.poster,item.kind)}<div class="sy-row-copy"><span class="sy-row-title" title="${esc(item.name)}">${esc(item.name)}</span><span class="sy-row-detail">${formatTime(item.at)}</span></div>${badge(item.kind)}</li>`
    ).join('') : '<li class="sy-empty">暂无已索引的入库影片</li>';
    media.forEach((item, index) => {
      if (item.poster || !item.tmdb_id || !['movie','tv'].includes(item.kind)) return;
      const thumb = recent.children[index].querySelector('.sy-thumb');
      api('/api/sy/catalog?' + new URLSearchParams({ id:item.tmdb_id, kind:item.kind })).then(result => {
        if (state.active && thumb.isConnected) thumb.insertAdjacentHTML('beforeend', syPosterImage(result.items[0]?.poster));
      }).catch(() => {});
    });
    state.trend = data.trend;
    renderTrend();
  }

  function bytes(value) {
    if (value == null) return '—';
    let units = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
    let index = 0;
    while (value >= 1024 && index < units.length - 1) {
      value /= 1024;
      index++;
    }
    return `${value.toFixed(index ? 1 : 0)} ${units[index]}`;
  }

  function renderSystem(data) {
    const cpu = data.cpu == null ? '—' : `${data.cpu.toFixed(1)}%`;
    const memory = data.memory ? `${Math.round(data.memory.used / data.memory.total * 100)}%` : '—';
    put('sySystemValues', `CPU ${cpu} · 内存 ${memory}`);
    put('syNetwork', data.receive_rate == null || data.send_rate == null ?
      (data.memory ? `内存 ${bytes(data.memory.used)} / ${bytes(data.memory.total)}` : '此环境无可用指标') :
      `↓ ${bytes(data.receive_rate)}/s · ↑ ${bytes(data.send_rate)}/s`);
    const disk = data.disk;
    const percent = disk ? Math.round(disk.used / disk.total * 100) : 0;
    put('syDiskValues', disk ? `${bytes(disk.used)} / ${bytes(disk.total)}` : '—');
    el('syDiskMeter').classList.toggle('hidden', !disk);
    el('syDiskMessage').classList.toggle('hidden', Boolean(disk));
    put('syDiskMessage', '无法读取 STRM 输出卷');
    el('syDiskProgress').value = percent;
    put('syDiskPercent', percent + '%');
  }

  async function loadSystem() {
    if (!state.active || document.hidden || state.systemBusy) return;
    state.systemBusy = true;
    try {
      const data = await api('/api/sy/system');
      if (state.active) renderSystem(data);
    } catch {
      if (state.active) renderSystem({});
    } finally {
      state.systemBusy = false;
    }
  }

  async function refresh() {
    const request = ++state.request;
    el('syRefresh').disabled = true;
    showError('syError', '');
    const zone = Intl.DateTimeFormat().resolvedOptions().timeZone || '';
    loadSystem();
    loadCalendar();
    try {
      const data = await api('/api/sy/dashboard?tz=' + encodeURIComponent(zone));
      if (state.active && request === state.request) renderDashboard(data);
    } catch (error) {
      if (state.active && request === state.request) showError('syError', '加载仪表盘失败 · ' + error.message);
    } finally {
      if (request === state.request) el('syRefresh').disabled = false;
    }
  }

  function renderTrend() {
    const days = state.trend.slice(-state.range);
    const archives = state.mode === 'archives';
    const fields = archives ? [['archived', '已归档']] : [['created', '新增 STRM'], ['updated', '更新 STRM']];
    const firstRun = state.trend.find(day => day.runs)?.day;
    const hasData = archives ? days.some(day => day.archived) : days.some(day => day.runs);
    const totals = fields.map(([key, label]) => `${label} ${fmt(days.reduce((sum, day) => sum + day[key], 0))}`);
    el('syTrendLegend').innerHTML = fields.map(([, label], i) => `<span class="${i ? 'sy-legend-alt' : ''}">${label}</span>`).join('');
    put('syTrendSummary', hasData ? `最近 ${state.range} 天 · ${totals.join(' · ')}` : '');
    const empty = el('syTrendEmpty');
    empty.textContent = archives ? '这段时间还没有归档记录' : '同步任务完成后，这里会显示新增和更新数量';
    empty.classList.toggle('hidden', hasData);
    el('syTrendData').classList.toggle('hidden', !hasData);
    el('syTrendData').open = false;
    el('syTrendTable').innerHTML = hasData ? `<table><thead><tr><th>日期</th>${fields.map(([, name]) => '<th>' + name + '</th>').join('')}</tr></thead><tbody>${days.map(day =>
      '<tr><td>' + day.day + '</td>' + fields.map(([key]) => '<td>' + (!archives && day.day < firstRun ? '—' : fmt(day[key])) + '</td>').join('') + '</tr>'
    ).join('')}</tbody></table>` : '';
    state.chart = { days, fields, firstRun: archives ? undefined : firstRun, hasData };
    el('syChartTooltip').classList.add('hidden');
    drawChart();
  }

  function drawChart() {
    if (!state.active || !state.chart) return;
    const canvas = el('syChart');
    const { width, height } = canvas.getBoundingClientRect();
    if (!width || !height) return;
    const ratio = Math.min(window.devicePixelRatio || 1, 2);
    canvas.width = Math.round(width * ratio);
    canvas.height = Math.round(height * ratio);
    const ctx = canvas.getContext('2d');
    ctx.setTransform(ratio, 0, 0, ratio, 0, 0);
    const { days, fields, firstRun, hasData } = state.chart;
    if (!hasData) return;
    const peak = Math.max(4, ...days.flatMap(day => fields.map(([field]) => day[field])));
    const base = 10 ** Math.floor(Math.log10(peak / 4));
    const step = Math.ceil(peak / 4 / base) * base;
    const left = Math.min(65, Math.max(35, fmt(step * 4).length * 7 + 7));
    const right = width - 19;
    const bottom = height - 28;
    const top = 10;
    const xOf = i => left + (right - left) * i / (days.length - 1);
    const yOf = n => bottom - (bottom - top) * n / (step * 4);
    const style = getComputedStyle(canvas);
    ctx.font = '11px system-ui';
    ctx.textBaseline = 'middle';
    ctx.fillStyle = style.getPropertyValue('--text-2');
    ctx.strokeStyle = style.getPropertyValue('--border');
    ctx.textAlign = 'right';
    for (let i = 0; i <= 4; i++) {
      const y = yOf(i * step);
      ctx.beginPath();
      ctx.moveTo(left, y);
      ctx.lineTo(right, y);
      ctx.stroke();
      ctx.fillText(fmt(i * step), left - 6, y);
    }
    ctx.textAlign = 'center';
    const tickStep = days.length === 7 ? (width < 310 ? 2 : 1) : (width < 360 ? 7 : 5);
    for (let i = 0; i < days.length; i++) {
      if ((days.length - 1 - i) % tickStep === 0) ctx.fillText(shortDay(days[i].day), xOf(i), bottom + 15);
    }
    const from = firstRun ? Math.max(0, days.findIndex(day => day.day >= firstRun)) : 0;
    const smoothPath = points => {
      if (points.length < 2) return;
      ctx.moveTo(points[0][0], points[0][1]);
      if (points.length === 2) {
        ctx.lineTo(points[1][0], points[1][1]);
        return;
      }
      for (let index = 0; index < points.length - 1; index++) {
        const previous = points[Math.max(0, index - 1)];
        const start = points[index];
        const end = points[index + 1];
        const next = points[Math.min(points.length - 1, index + 2)];
        ctx.bezierCurveTo(
          start[0] + (end[0] - previous[0]) / 6,
          start[1] + (end[1] - previous[1]) / 6,
          end[0] - (next[0] - start[0]) / 6,
          end[1] - (next[1] - start[1]) / 6,
          end[0],
          end[1]
        );
      }
    };
    const trendGradient = (series, top, bottom) => {
      const gradient = ctx.createLinearGradient(0, top, 0, bottom);
      gradient.addColorStop(0, colors[series] + '38');
      gradient.addColorStop(1, colors[series] + '06');
      return gradient;
    };
    fields.forEach(([field], series) => {
      const points = days.slice(from).map((day, i) => [xOf(i + from), yOf(day[field])]);
      const color = colors[series];
      if (points.length > 1) {
        ctx.fillStyle = trendGradient(series, top, bottom);
        ctx.beginPath();
        ctx.moveTo(points[0][0], bottom);
        smoothPath(points);
        ctx.lineTo(points.at(-1)[0], bottom);
        ctx.closePath();
        ctx.fill();
      }
      ctx.beginPath();
      smoothPath(points);
      ctx.strokeStyle = color;
      ctx.lineWidth = 2.4;
      ctx.lineJoin = 'round';
      ctx.stroke();
      if (days.length <= 7 || points.length === 1) {
        ctx.fillStyle = color;
        points.forEach(([x, y]) => {
          ctx.beginPath();
          ctx.arc(x, y, 3, 0, 2 * Math.PI);
          ctx.fill();
        });
      }
    });
    Object.assign(state.chart, { left, right });
  }

  function showChartPoint(event) {
    const { days, fields, firstRun, hasData, left, right } = state.chart || {};
    if (!hasData || right <= left) return;
    const tooltip = el('syChartTooltip');
    const rect = el('syChart').getBoundingClientRect();
    const index = Math.min(days.length - 1, Math.max(0, Math.round((event.clientX - rect.left - left) * (days.length - 1) / (right - left))));
    const day = days[index];
    const counts = firstRun && day.day < firstRun ? '暂无记录' : fields.map(([field, label]) => `${label} ${fmt(day[field])}`).join(' · ');
    tooltip.textContent = shortDay(day.day) + ' · ' + counts;
    tooltip.classList.remove('hidden');
    tooltip.style.left = Math.max(0, Math.min(event.clientX - rect.left + 8, rect.width - tooltip.offsetWidth)) + 'px';
  }

  function renderCalendar(loading = false, message = '') {
    const month = state.view === 'month';
    const days = month ? 42 : 7;
    put('syWeekTitle', month ? state.day.slice(0, 7).replace('-', '/') : `${shortDay(state.week)} – ${shortDay(offsetDay(state.week, 6))}`);
    el('syWeekPrevious').setAttribute('aria-label', month ? '上个月' : '上一周');
    el('syWeekNext').setAttribute('aria-label', month ? '下个月' : '下一周');
    put('syDayTitle', `${state.day === today() ? '今天 · ' : ''}${shortDay(state.day)}`);
    const counts = new Map();
    const visible = state.subscriptions.filter(item => state.kind === 'all' || item.kind === state.kind);
    visible.forEach(item => counts.set(item.day, 1 + (counts.get(item.day) || 0)));
    el('syWeekDays').innerHTML = Array.from({ length: days }, (_, i) => {
      const name = weekday[i % 7];
      const day = offsetDay(state.week, i);
      if (month && day.slice(0, 7) !== state.day.slice(0, 7)) return '<span aria-hidden="true"></span>';
      return `<button type="button" data-day="${day}" aria-pressed="${day === state.day}" aria-label="${day} ${name}"><small>${name}</small><strong>${dateOf(day).getDate()}</strong><small>${loading ? '—' : (counts.get(day) || 0) + ' 项'}</small></button>`;
    }).join('');
    const items = visible.filter(item => item.day === state.day);
    put('syDayCount', items.length && !loading && !message ? `${items.length} 项订阅安排` : '');
    el('sySubscriptions').innerHTML = items.length && !loading && !message ? items.map(item => {
      const date = today();
      const status = item.in_library ? '已入库' : item.day < date ? '待补' : item.day === date ? '今天' : '将更';
      const tone = item.in_library ? 'success' : item.day < date ? 'failed' : 'running';
      const details = item.episode || (item.season ? `第 ${item.season} 季` : statusNames[item.kind]);
      return `<li class="sy-calendar-entry">
        ${thumbnail(item.poster,item.kind)}
        <div class="sy-row-copy"><strong class="sy-row-title" title="${esc(item.title)}">${esc(item.title)}</strong><span class="sy-row-detail">${esc(details)}</span></div>
        <span class="sy-badge" data-status="${tone}">${status}</span>
        ${item.season ? '' : `<span class="sy-sub-actions"><button type="button" class="sy-link" data-edit="${item.id}">编辑</button><button type="button" class="sy-link" data-remove="${item.id}">删除</button></span>`}
        </li>`;
    }).join('') : `<li class="sy-empty">${esc(message || (loading ? '正在加载…' : '当天暂无订阅安排'))}</li>`;
  }

  async function loadCalendar() {
    const request = ++state.calendarRequest;
    state.subscriptions = [];
    renderCalendar(true);
    try {
      const data = await api('/api/sy/calendar?from=' + state.week + '&days=' + (state.view === 'month' ? 42 : 7));
      if ((state.active || state.alone) && request === state.calendarRequest) {
        state.subscriptions = data;
        renderCalendar();
      }
    } catch (error) {
      if ((state.active || state.alone) && request === state.calendarRequest) renderCalendar(false, '加载日历失败 · ' + error.message);
    }
  }

  function selectDay(day) {
    state.day = day;
    const week = calendarStart(day);
    if (week !== state.week) {
      state.week = week;
      return loadCalendar();
    }
    renderCalendar();
  }

  function calendarStart(day) {
    return monday(state.view === 'month' ? day.slice(0, 7) + '-01' : day);
  }

  function shiftCalendar(direction) {
    if (state.view === 'week') return selectDay(offsetDay(state.day, 7 * direction));
    const date = dateOf(state.day);
    date.setDate(1);
    date.setMonth(date.getMonth() + direction);
    return selectDay(localDay(date));
  }

  function updateEpisode() {
    el('syEpisodeField').classList.toggle('hidden', el('syInputKind').value === 'movie');
  }

  function openSubscription(item = {}) {
    const dialog = el('sySubscriptionDialog');
    if (dialog.open) return;
    state.edit = item.id || 0;
    put('sySubscriptionTitle', state.edit ? '编辑订阅' : '添加订阅');
    el('syInputTitle').value = item.title || '';
    el('syInputKind').value = item.kind || (state.kind === 'movie' ? 'movie' : 'tv');
    el('syInputDay').value = item.day || state.day;
    el('syInputEpisode').value = item.episode || '';
    updateEpisode();
    showError('syFormError', '');
    dialog.showModal();
  }

  async function saveSubscription(event) {
    event.preventDefault();
    const data = Object.fromEntries(new FormData(event.currentTarget));
    const id = state.edit;
    el('sySaveSubscription').disabled = true;
    try {
      await api('/api/sy/subscriptions' + (id ? '/' + id : ''), { method: id ? 'PUT' : 'POST', body: JSON.stringify(data) });
      el('sySubscriptionDialog').close();
      state.day = data.day;
      state.week = calendarStart(data.day);
      if (state.kind !== 'all' && state.kind !== data.kind) {
        state.kind = data.kind;
        markSegments('syCalendarKind', state.kind, 'kind');
      }
      await loadCalendar();
    } catch (error) {
      showError('syFormError', error.message);
    } finally {
      el('sySaveSubscription').disabled = false;
    }
  }

  async function removeSubscription(item, button) {
    if (!confirm('删除这条订阅？')) return;
    button.disabled = true;
    try {
      await api('/api/sy/subscriptions/' + item.id, { method: 'DELETE' });
      await loadCalendar();
    } catch (error) {
      toast(error.message);
      button.disabled = false;
    }
  }

  const on = (id, event, callback) => el(id).addEventListener(event, callback);
  on('syRefresh', 'click', refresh);
  on('syChart', 'pointermove', showChartPoint);
  on('syChart', 'pointerleave', () => el('syChartTooltip').classList.add('hidden'));
  new ResizeObserver(drawChart).observe(el('syChart'));
  for (const [id, field] of [['syTrendMode', 'mode'], ['syTrendRange', 'range'], ['syCalendarKind', 'kind']]) {
    on(id, 'click', event => {
      const button = event.target.closest('button');
      if (!button) return;
      state[field] = field === 'range' ? Number(button.dataset[field]) : button.dataset[field];
      markSegments(id, state[field], field);
      if (field === 'kind') renderCalendar();
      else renderTrend();
    });
  }
  on('syWeekPrevious', 'click', () => shiftCalendar(-1));
  on('syWeekNext', 'click', () => shiftCalendar(1));
  on('syCalendarView', 'click', event => {
    const view = event.target.closest('button')?.dataset.view;
    if (!view || view === state.view) return;
    state.view = view;
    state.week = calendarStart(state.day);
    markSegments('syCalendarView', view, 'view');
    loadCalendar();
  });
  on('syWeekToday', 'click', () => selectDay(today()));
  on('syWeekDays', 'click', event => {
    const button = event.target.closest('button[data-day]');
    if (button) {
      selectDay(button.dataset.day);
      el('syWeekDays').querySelector('[aria-pressed=true]')?.focus();
    }
  });
  on('syInputKind', 'change', updateEpisode);
  on('syCancelSubscription', 'click', () => el('sySubscriptionDialog').close());
  on('sySubscriptionForm', 'submit', saveSubscription);
  on('sySubscriptions', 'click', event => {
    const button = event.target.closest('button');
    if (!button) return;
    const id = Number(button.dataset.edit || button.dataset.remove);
    const item = state.subscriptions.find(entry => entry.id === id);
    if (!item) return;
    if (button.dataset.edit) openSubscription(item);
    else removeSubscription(item, button);
  });
  on('tab-sy-dashboard', 'click', event => {
    const link = event.target.closest('[data-sy-open]');
    if (!link) return;
    if (link.dataset.syOpen === 'calendar') {
      switchTab('sy-subscriptions', 'calendar');
      return;
    }
    switchTab('sync-hub');
    if (link.dataset.syOpen === 'records') document.querySelector('#tab-sync-hub .sync-panel-rec')?.scrollIntoView({ block: 'start' });
  });
  document.addEventListener('error', event => {
    if (event.target instanceof HTMLImageElement && event.target.parentElement?.classList.contains('sy-thumb')) event.target.remove();
  }, true);

  function toggleGroup(force) {
    const head = el('syGroupHead');
    const open = force ?? head.getAttribute('aria-expanded') !== 'true';
    head.setAttribute('aria-expanded', String(open));
    head.classList.toggle('open', open);
    el('syGroupSub').classList.toggle('hidden', !open);
  }

  window.syDashboard = {
    toggleGroup,
    setCalendarHost(standalone) {
      if (standalone === state.alone) return;
      state.alone = standalone;
      el(standalone ? 'syStandaloneCalendar' : 'syCalendarHome').append(el('syCalendarPanel'));
      if (standalone) loadCalendar();
    },
    activate() {
      toggleGroup(true);
      state.active = true;
      el('syGroupHead').classList.add('group-active');
      if (state.timer == null) state.timer = setInterval(loadSystem, 15000);
      refresh();
    },
    deactivate() {
      state.active = false;
      el('syGroupHead').classList.remove('group-active');
      clearInterval(state.timer);
      state.timer = null;
      el('sySubscriptionDialog').close();
    },
  };
})();

