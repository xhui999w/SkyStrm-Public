(() => {
  const MP_TOKEN_GROUPS = [
    {
      group: '字幕 & 配音',
      items: [
        { key: 'SPECSUB',  label: '特效字幕' },
        { key: 'CNSUB',    label: '中文字幕' },
        { key: 'CNVO',     label: '国语配音' },
        { key: '!CNVO',    label: '排除: 国语配音' },
        { key: 'HKVO',     label: '粤语配音' },
        { key: '!HKVO',    label: '排除: 粤语配音' },
        { key: 'OFFICIAL', label: '官种' },
      ],
    },
    {
      group: '促销',
      items: [
        { key: 'FREE', label: '促销: 免费' },
      ],
    },
    {
      group: '分辨率',
      items: [
        { key: '4K',    label: '4K' },
        { key: '1080P', label: '1080P' },
        { key: '720P',  label: '720P' },
        { key: '!720P', label: '排除: 720P' },
      ],
    },
    {
      group: '视频质量',
      items: [
        { key: 'BLU',     label: '蓝光原盘' },
        { key: '!BLU',    label: '排除: 蓝光原盘' },
        { key: 'BLURAY',  label: 'BLURAY' },
        { key: '!BLURAY', label: '排除: BLURAY' },
        { key: 'UHD',     label: 'UHD' },
        { key: '!UHD',    label: '排除: UHD' },
        { key: 'REMUX',   label: 'REMUX' },
        { key: '!REMUX',  label: '排除: REMUX' },
        { key: 'WEBDL',   label: 'WEB-DL' },
        { key: '!WEBDL',  label: '排除: WEB-DL' },
        { key: '60FPS',   label: '60fps' },
        { key: '!60FPS',  label: '排除: 60fps' },
      ],
    },
    {
      group: '编码',
      items: [
        { key: 'H265',  label: 'H265' },
        { key: '!H265', label: '排除: H265' },
        { key: 'H264',  label: 'H264' },
        { key: '!H264', label: '排除: H264' },
      ],
    },
    {
      group: '画面 / 音画效果',
      items: [
        { key: 'DOLBY',  label: '杜比视界' },
        { key: '!DOLBY', label: '排除: 杜比视界' },
        { key: 'ATMOS',  label: '杜比全景声' },
        { key: '!ATMOS', label: '排除: 杜比全景声' },
        { key: 'HDR',    label: 'HDR' },
        { key: '!HDR',   label: '排除: HDR' },
        { key: 'SDR',    label: 'SDR' },
        { key: '!SDR',   label: '排除: SDR' },
        { key: '3D',     label: '3D' },
        { key: '!3D',    label: '排除: 3D' },
      ],
    },
  ];
  const MP_TOKENS = MP_TOKEN_GROUPS.flatMap(g => g.items);

  // Clean 10-tier 「质量优先」 preset (concise, zero dead rules, fits on one screen)
  const MP_WOBAO_PRESET = {
    name: '质量优先',
    description: '精简 10 档主力策略：兼顾 4K REMUX、特效字幕、60FPS 高帧与 4K/1080P 兜底，排除 H&R / ISO / BDMV',
    enabled: true,
    source_priority: 'cloud_first',
    include: '',
    exclude: 'H&R, ISO, BDMV',
    min_resolution: '1080p',
    strict_tier_match: false,
    tier_items: [
      { name: '特效字幕 · 顶配', enabled: true, tokens: ['SPECSUB', '4K', 'REMUX', 'H265', 'DOLBY', 'ATMOS'] },
      { name: '特效字幕 · 高帧', enabled: true, tokens: ['SPECSUB', '4K', 'H265', '60FPS'] },
      { name: 'REMUX · 杜比', enabled: true, tokens: ['4K', 'REMUX', 'DOLBY'] },
      { name: 'REMUX · 基础', enabled: true, tokens: ['4K', 'REMUX'] },
      { name: '4K · WEB-DL · 杜比', enabled: true, tokens: ['4K', 'WEBDL', 'H265', 'DOLBY', 'ATMOS'] },
      { name: '4K · 高帧 60FPS', enabled: true, tokens: ['4K', 'H265', '60FPS'] },
      { name: '4K · WEB-DL', enabled: true, tokens: ['4K', 'WEBDL', 'H265'] },
      { name: '4K · 基础', enabled: true, tokens: ['4K'] },
      { name: '1080P · H265', enabled: true, tokens: ['1080P', 'H265'] },
      { name: '1080P · 兜底', enabled: true, tokens: ['1080P'] },
    ],
    priority_tiers: [
      'SPECSUB & 4K & REMUX & H265 & DOLBY & ATMOS',
      'SPECSUB & 4K & H265 & 60FPS',
      '4K & REMUX & DOLBY',
      '4K & REMUX',
      '4K & WEBDL & H265 & DOLBY & ATMOS',
      '4K & H265 & 60FPS',
      '4K & WEBDL & H265',
      '4K',
      '1080P & H265',
      '1080P',
    ],
    sort_order: ['source', 'free', 'quality', 'seeders', 'size'],
  };

  let pluginCategories = [];
  let dragPluginKey = '';
  let dragFromCatID = '';

  let sySettingsCache = null;
  let editingRuleIdx = -1; // -1 = list view, -2 = new rule, >=0 = edit existing
  let editingTiers = [];   // array of arrays of token strings

  function esc(v) {
    return String(v == null ? '' : v)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function renderPluginCard(p, catID) {
    let cfgClick = `openPluginModal('${esc(p.key)}')`;
    let actClick = `runPluginNow('${esc(p.key)}')`;
    let actLabel = '▷ 立即运行';
    if (p.key === 'org_recognition') {
      cfgClick = 'openRecogPluginModal()';
      actLabel = '↻ 更新识别词';
    } else if (p.key === 'org_rename') {
      cfgClick = 'openRenamePluginModal()';
      actClick = `openVarHelpModal('vars')`;
      actLabel = '📖 变量与语法';
    } else if (p.key === 'org_category' || p.key === 'org_wash') {
      cfgClick = `openPolicyPluginModal('${esc(p.key)}')`;
      actLabel = '▷ 校验策略';
    } else if (p.key === 'watcher_upload') {
      cfgClick = 'openWatcherPluginModal()';
      actClick = 'openWatcherPluginModal()';
      actLabel = '📋 上传记录';
    }
    return `
      <div class="plugin-card ${p.enabled ? 'enabled' : ''}" draggable="true" data-plugin="${esc(p.key)}" data-cat="${esc(catID)}">
        <span class="plugin-dot"></span>
        <div class="plugin-head">
          <div class="plugin-title" title="拖动调整顺序或跨分类移动"><span class="pl-drag-grip">⋮⋮</span>${esc(p.name)}</div>
          <div class="plugin-ctrl">
            <span class="plugin-pill">${p.enabled ? '已启用' : '未启用'}</span>
            <button type="button" class="mini-sw ${p.enabled ? 'on' : ''}" onclick="togglePlugin('${esc(p.key)}', ${!p.enabled})" title="启用/禁用"></button>
          </div>
        </div>
        <div class="plugin-desc">${esc(p.description)}</div>
        ${p.last_run_summary ? `<div class="plugin-meta" title="${esc(p.last_run_summary)}">最近：${esc(p.last_run_summary)}</div>` : ''}
        <div class="plugin-actions">
          <button type="button" class="plugin-btn" onclick="${cfgClick}">⚙ 配置规则</button>
          <button type="button" class="plugin-btn" onclick="${actClick}">${actLabel}</button>
        </div>
      </div>`;
  }

  function renderCategorizedPlugins() {
    const host = document.getElementById('pluginsGrid');
    if (!host) return;
    const byKey = new Map((window.pluginsCache || []).map(p => [p.key, p]));

    host.className = 'pl-cats-stack';
    host.innerHTML = pluginCategories.map(cat => {
      const items = (cat.keys || []).map(k => byKey.get(k)).filter(Boolean);
      return `
        <section class="pl-cat-box" data-cat-id="${esc(cat.id)}">
          <div class="pl-cat-head">
            <div class="pl-cat-title">
              <span class="pl-cat-bar"></span>
              <h3>${esc(cat.name)}</h3>
              <span class="pl-cat-cnt">${items.length} 个插件</span>
            </div>
            <div class="pl-cat-ops">
              <button type="button" class="btn btn-default" style="padding:4px 10px;font-size:12px;" onclick="pluginCenter.renameCategory('${esc(cat.id)}')">重命名</button>
              ${pluginCategories.length > 1 ? `<button type="button" class="btn btn-danger-soft" style="padding:4px 10px;font-size:12px;" onclick="pluginCenter.deleteCategory('${esc(cat.id)}')">删除分类</button>` : ''}
            </div>
          </div>
          <div class="plugin-grid pl-dropzone" data-drop-cat="${esc(cat.id)}">
            ${items.length ? items.map(p => renderPluginCard(p, cat.id)).join('') : '<div class="pl-cat-empty">可将任意插件卡片拖动到此分类中</div>'}
          </div>
        </section>`;
    }).join('');

    bindDragEvents(host);
  }

  function bindDragEvents(host) {
    host.querySelectorAll('.plugin-card[draggable="true"]').forEach(card => {
      card.addEventListener('dragstart', e => {
        dragPluginKey = card.dataset.plugin || '';
        dragFromCatID = card.dataset.cat || '';
        card.classList.add('is-dragging');
        e.dataTransfer.effectAllowed = 'move';
        try { e.dataTransfer.setData('text/plain', dragPluginKey); } catch {}
      });
      card.addEventListener('dragend', () => {
        card.classList.remove('is-dragging');
        host.querySelectorAll('.is-dragover').forEach(el => el.classList.remove('is-dragover'));
        dragPluginKey = '';
        dragFromCatID = '';
      });
      card.addEventListener('dragover', e => {
        if (!dragPluginKey || card.dataset.plugin === dragPluginKey) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        card.classList.add('is-dragover');
      });
      card.addEventListener('dragleave', () => card.classList.remove('is-dragover'));
      card.addEventListener('drop', e => {
        if (!dragPluginKey || card.dataset.plugin === dragPluginKey) return;
        e.preventDefault();
        e.stopPropagation();
        card.classList.remove('is-dragover');
        movePlugin(dragPluginKey, card.dataset.cat, card.dataset.plugin);
      });
    });

    host.querySelectorAll('.pl-dropzone').forEach(zone => {
      zone.addEventListener('dragover', e => {
        if (!dragPluginKey) return;
        e.preventDefault();
        e.dataTransfer.dropEffect = 'move';
        zone.classList.add('is-dragover');
      });
      zone.addEventListener('dragleave', e => {
        if (!zone.contains(e.relatedTarget)) zone.classList.remove('is-dragover');
      });
      zone.addEventListener('drop', e => {
        if (!dragPluginKey) return;
        e.preventDefault();
        zone.classList.remove('is-dragover');
        movePlugin(dragPluginKey, zone.dataset.dropCat, '');
      });
    });
  }

  async function saveCategories(msg) {
    try {
      pluginCategories = await window.api('/api/plugins/categories', {
        method: 'PUT',
        body: JSON.stringify(pluginCategories),
      });
      renderCategorizedPlugins();
      if (msg && typeof window.toast === 'function') window.toast(msg);
    } catch (e) {
      if (typeof window.toast === 'function') window.toast('保存分类失败：' + (e.message || e));
    }
  }

  function movePlugin(key, targetCatID, beforeKey) {
    if (!key || !targetCatID) return;
    // Remove from all categories first
    pluginCategories.forEach(c => {
      c.keys = (c.keys || []).filter(k => k !== key);
    });
    const dst = pluginCategories.find(c => c.id === targetCatID);
    if (!dst) return;
    if (beforeKey) {
      const idx = dst.keys.indexOf(beforeKey);
      if (idx >= 0) dst.keys.splice(idx, 0, key);
      else dst.keys.push(key);
    } else {
      dst.keys.push(key);
    }
    saveCategories('已保存插件分类与排序');
  }

  async function loadPluginsCategorized() {
    const [plugins, cats] = await Promise.all([
      window.api('/api/plugins'),
      window.api('/api/plugins/categories').catch(() => []),
    ]);
    window.pluginsCache = plugins || [];
    pluginCategories = Array.isArray(cats) && cats.length ? cats : [
      { id: 'strm', name: 'STRM 管理插件', keys: (plugins || []).map(p => p.key) },
    ];
    renderCategorizedPlugins();
  }

  function addCategory() {
    const name = prompt('请输入新的插件大分类名称（如：网盘清理、PT 辅助）：', '');
    if (!name || !name.trim()) return;
    const id = 'cat_' + Date.now().toString(36);
    pluginCategories.push({ id, name: name.trim(), keys: [] });
    saveCategories('已新建分类：' + name.trim());
  }

  function renameCategory(id) {
    const cat = pluginCategories.find(c => c.id === id);
    if (!cat) return;
    const next = prompt('修改分类名称：', cat.name);
    if (!next || !next.trim() || next.trim() === cat.name) return;
    cat.name = next.trim();
    saveCategories('已重命名分类');
  }

  function deleteCategory(id) {
    if (pluginCategories.length <= 1) return window.toast('至少保留一个插件分类');
    const cat = pluginCategories.find(c => c.id === id);
    if (!cat) return;
    if (!confirm(`确定删除分类「${cat.name}」吗？该分类下的插件会自动移入第一个分类，不会丢失。`)) return;
    const rest = pluginCategories.filter(c => c.id !== id);
    rest[0].keys = [...(rest[0].keys || []), ...(cat.keys || [])];
    pluginCategories = rest;
    saveCategories('已删除分类');
  }

  // ---- MP-style Subscribe Rules Plugin Modal ----
  function parseTierTokens(tierStr) {
    return String(tierStr || '').split('&').map(s => s.trim().toUpperCase()).filter(Boolean);
  }

  function tokenLabel(tok) {
    const f = MP_TOKENS.find(x => x.key === tok);
    return f ? f.label : tok;
  }

  async function ensureSYSettings() {
    sySettingsCache = await window.api('/api/sy/settings');
    if (!sySettingsCache.rules) sySettingsCache.rules = [];
    return sySettingsCache;
  }

  async function persistSYSettings(msg) {
    await window.api('/api/sy/settings', {
      method: 'PUT',
      body: JSON.stringify(sySettingsCache),
    });
    if (msg) window.toast(msg);
  }

  async function importMPPreset() {
    try {
      await ensureSYSettings();
      const preset = {
        ...MP_WOBAO_PRESET,
        enabled: true,
        exclude: 'H&R, ISO, BDMV',
        min_resolution: '1080p',
      };
      const idx = sySettingsCache.rules.findIndex(r => r.name === preset.name);
      if (idx >= 0) sySettingsCache.rules[idx] = preset;
      else sySettingsCache.rules.unshift(preset);
      sySettingsCache.default_rule = preset.name;
      await persistSYSettings(`已导入 组合规则「${preset.name}」并设为默认订阅规则`);
      window.dispatchEvent(new CustomEvent('skystrm:sy-settings-updated', { detail: sySettingsCache }));
      loadPluginsCategorized();
    } catch (e) {
      window.toast('导入失败：' + (e.message || e));
    }
  }

  async function openSubRulesModal(targetRule) {
    if (window.rulesWorkbench && typeof window.rulesWorkbench.open === 'function') {
      return window.rulesWorkbench.open(targetRule);
    }
    try {
      await ensureSYSettings();
      editingRuleIdx = -1;
      renderSubRulesModal();
      document.getElementById('sySubRulesPluginModal').classList.remove('hidden');
    } catch (e) {
      window.toast('读取订阅规则失败：' + (e.message || e));
    }
  }

  function renderSubRulesModal() {
    const body = document.getElementById('sySubRulesPluginBody');
    if (!body || !sySettingsCache) return;
    const rules = sySettingsCache.rules || [];
    const defRule = sySettingsCache.default_rule || '';

    if (editingRuleIdx === -1) {
      body.innerHTML = `
        <div style="display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;margin-bottom:14px;">
          <div style="font-size:12.5px;color:var(--muted);">共 <b>${rules.length}</b> 个规则组 · 当前默认：<b style="color:var(--primary);">${esc(defRule || '全局策略')}</b></div>
          <div style="display:flex;gap:8px;flex-wrap:wrap;">
            <button type="button" class="btn btn-default" onclick="pluginCenter.importMPPreset()">📥 一键导入 组合规则（质量优先）</button>
            <button type="button" class="btn btn-primary" onclick="pluginCenter.editRule(-2)">+ 新建规则组</button>
          </div>
        </div>
        ${rules.length ? `
          <div style="display:flex;flex-direction:column;gap:10px;max-height:58vh;overflow-y:auto;">
            ${rules.map((r, i) => {
              const isDef = r.name === defRule;
              const tiersCnt = (r.priority_tiers || []).length;
              return `
                <div style="padding:12px 14px;border-radius:10px;background:var(--surface-2);border:1px solid ${isDef ? 'var(--primary)' : 'var(--border)'};display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:10px;">
                  <div style="min-width:0;flex:1;">
                    <div style="font-weight:700;font-size:14px;color:var(--text);display:flex;align-items:center;gap:6px;flex-wrap:wrap;">
                      ${esc(r.name)}
                      ${isDef ? '<span class="badge b-ok">默认规则</span>' : ''}
                      ${tiersCnt ? `<span class="badge b-info">${tiersCnt} 级 MP 优先级</span>` : ''}
                      ${r.exclude ? `<span class="badge b-warn">排除: ${esc(r.exclude)}</span>` : ''}
                    </div>
                    <div style="font-size:12px;color:var(--muted);margin-top:3px;">${esc(r.description || '未填写描述')}</div>
                  </div>
                  <div style="display:flex;gap:6px;flex-shrink:0;">
                    ${!isDef ? `<button type="button" class="btn btn-default" style="padding:4px 9px;font-size:12px;" onclick="pluginCenter.setDefaultRule('${esc(r.name)}')">设为默认</button>` : ''}
                    <button type="button" class="btn btn-default" style="padding:4px 9px;font-size:12px;" onclick="pluginCenter.editRule(${i})">编辑</button>
                    <button type="button" class="btn btn-danger-soft" style="padding:4px 9px;font-size:12px;" onclick="pluginCenter.deleteRule(${i})">删除</button>
                  </div>
                </div>`;
            }).join('')}
          </div>
        ` : '<div style="padding:36px 16px;text-align:center;color:var(--muted);border:1px dashed var(--border);border-radius:10px;">暂无订阅规则组，点击上方「一键导入 组合规则」或「新建规则组」。</div>'}
      `;
      return;
    }

    const cur = editingRuleIdx >= 0 ? rules[editingRuleIdx] : {
      name: '',
      description: '',
      source_priority: 'cloud_first',
      include: '',
      exclude: 'H&R',
      only_free: false,
      min_seeders: 0,
      priority_tiers: ['REMUX & SPECSUB & H265 & DOLBY', '4K & WEBDL & SPECSUB & DOLBY', '1080P & WEBDL & CNSUB'],
    };
    if (!editingTiers.length && (cur.priority_tiers || []).length) {
      editingTiers = cur.priority_tiers.map(parseTierTokens);
    }

    body.innerHTML = `
      <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:12px;">
        <button type="button" class="btn btn-default" style="padding:4px 10px;font-size:12px;" onclick="pluginCenter.backToRuleList()">← 返回规则列表</button>
        <div style="font-weight:700;font-size:14px;">${editingRuleIdx >= 0 ? '编辑规则组' : '新建规则组'}</div>
      </div>
      <div style="display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin-bottom:12px;">
        <label style="display:flex;flex-direction:column;gap:4px;font-size:12.5px;color:var(--text-2);">
          规则名称
          <input id="mpRuleName" type="text" value="${esc(cur.name)}" placeholder="例如：质量优先" />
        </label>
        <label style="display:flex;flex-direction:column;gap:4px;font-size:12.5px;color:var(--text-2);">
          来源渠道优先级
          <select id="mpRuleSource">
            <option value="" ${!cur.source_priority ? 'selected' : ''}>跟随全局策略</option>
            <option value="cloud_first" ${cur.source_priority === 'cloud_first' ? 'selected' : ''}>网盘优先 · PT 兜底</option>
            <option value="pt_first" ${cur.source_priority === 'pt_first' ? 'selected' : ''}>PT 优先 · 网盘兜底</option>
            <option value="cloud_only" ${cur.source_priority === 'cloud_only' ? 'selected' : ''}>仅网盘</option>
            <option value="pt_only" ${cur.source_priority === 'pt_only' ? 'selected' : ''}>仅 PT</option>
          </select>
        </label>
        <label style="display:flex;flex-direction:column;gap:4px;font-size:12.5px;color:var(--text-2);">
          必须包含关键词（逗号分隔）
          <input id="mpRuleInclude" type="text" value="${esc(cur.include || '')}" placeholder="可选" />
        </label>
        <label style="display:flex;flex-direction:column;gap:4px;font-size:12.5px;color:var(--text-2);">
          排除关键词（逗号分隔）
          <input id="mpRuleExclude" type="text" value="${esc(cur.exclude || '')}" placeholder="例如：H&R, CAM, TC" />
        </label>
        <label style="grid-column:span 2;display:flex;flex-direction:column;gap:4px;font-size:12.5px;color:var(--text-2);">
          规则说明
          <input id="mpRuleDesc" type="text" value="${esc(cur.description || '')}" placeholder="简短描述此规则适用场景" />
        </label>
      </div>

      <div style="display:flex;align-items:center;justify-content:space-between;margin:12px 0 8px;">
        <div style="font-size:13px;font-weight:700;color:var(--text);">多级组合多级优先级（从高到低匹配，同级内标签需同时满足）</div>
        <button type="button" class="btn btn-default" style="padding:4px 10px;font-size:12px;" onclick="pluginCenter.addTier()">+ 添加优先级</button>
      </div>
      <div id="mpTiersList" style="display:flex;flex-direction:column;gap:8px;max-height:36vh;overflow-y:auto;padding-right:4px;">
        ${editingTiers.map((toks, ti) => `
          <div style="padding:10px 12px;border-radius:10px;background:var(--surface-2);border:1px solid var(--border);">
            <div style="display:flex;align-items:center;justify-content:space-between;margin-bottom:8px;">
              <b style="font-size:12.5px;color:var(--primary);">优先级 ${ti + 1}</b>
              <div style="display:flex;gap:4px;">
                <button type="button" class="btn btn-default" style="padding:2px 7px;font-size:11px;" onclick="pluginCenter.moveTier(${ti}, -1)" ${ti === 0 ? 'disabled' : ''}>↑</button>
                <button type="button" class="btn btn-default" style="padding:2px 7px;font-size:11px;" onclick="pluginCenter.moveTier(${ti}, 1)" ${ti === editingTiers.length - 1 ? 'disabled' : ''}>↓</button>
                <button type="button" class="btn btn-danger-soft" style="padding:2px 7px;font-size:11px;" onclick="pluginCenter.removeTier(${ti})">×</button>
              </div>
            </div>
            <div style="display:flex;flex-direction:column;gap:7px;">
              ${MP_TOKEN_GROUPS.map(grp => `
                <div style="display:flex;align-items:flex-start;gap:8px;flex-wrap:wrap;">
                  <span style="font-size:11px;color:var(--muted);min-width:82px;padding-top:4px;font-weight:600;">${esc(grp.group)}</span>
                  <div style="display:flex;flex-wrap:wrap;gap:5px;flex:1;">
                    ${grp.items.map(t => {
                      const on = toks.includes(t.key) || (t.key === '!CNVO' && toks.includes('NO_CNVO'));
                      const isNeg = t.key.startsWith('!');
                      const activeBg = isNeg ? 'var(--danger-soft)' : 'var(--primary-soft)';
                      const activeBd = isNeg ? 'var(--danger)' : 'var(--primary)';
                      const activeClr = isNeg ? 'var(--danger)' : 'var(--primary)';
                      return `<button type="button" onclick="pluginCenter.toggleTierToken(${ti}, '${t.key}')" style="padding:3px 8px;border-radius:7px;font-size:11.5px;cursor:pointer;border:1px solid ${on ? activeBd : 'var(--border)'};background:${on ? activeBg : 'var(--surface)'};color:${on ? activeClr : 'var(--text-2)'};font-weight:${on ? '600' : '400'};">${on ? '✓ ' : ''}${esc(t.label)}</button>`;
                    }).join('')}
                  </div>
                </div>
              `).join('')}
            </div>
          </div>
        `).join('')}
      </div>
      <div style="display:flex;justify-content:flex-end;gap:8px;margin-top:14px;">
        <button type="button" class="btn btn-default" onclick="pluginCenter.backToRuleList()">取消</button>
        <button type="button" class="btn btn-primary" onclick="pluginCenter.saveRuleEditor()">💾 保存规则组</button>
      </div>
    `;
  }

  window.pluginCenter = {
    load: loadPluginsCategorized,
    addCategory,
    renameCategory,
    deleteCategory,
    openSubRulesModal,
    importMPPreset,
    backToRuleList() {
      editingRuleIdx = -1;
      editingTiers = [];
      renderSubRulesModal();
    },
    editRule(idx) {
      editingRuleIdx = idx;
      const cur = idx >= 0 ? (sySettingsCache.rules || [])[idx] : null;
      editingTiers = cur && (cur.priority_tiers || []).length
        ? cur.priority_tiers.map(parseTierTokens)
        : [['REMUX', 'SPECSUB', 'H265', 'DOLBY'], ['4K', 'WEBDL', 'SPECSUB', 'DOLBY'], ['1080P', 'WEBDL', 'CNSUB']];
      renderSubRulesModal();
    },
    addTier() {
      editingTiers.push(['4K', 'WEBDL', 'CNSUB']);
      renderSubRulesModal();
    },
    removeTier(ti) {
      editingTiers.splice(ti, 1);
      renderSubRulesModal();
    },
    moveTier(ti, dir) {
      const ni = ti + dir;
      if (ni < 0 || ni >= editingTiers.length) return;
      [editingTiers[ti], editingTiers[ni]] = [editingTiers[ni], editingTiers[ti]];
      renderSubRulesModal();
    },
    toggleTierToken(ti, key) {
      const arr = editingTiers[ti] || [];
      const i = arr.indexOf(key);
      if (i >= 0) arr.splice(i, 1);
      else arr.push(key);
      editingTiers[ti] = arr;
      renderSubRulesModal();
    },
    async setDefaultRule(name) {
      sySettingsCache.default_rule = name;
      await persistSYSettings('已设为默认订阅规则：' + name);
      renderSubRulesModal();
    },
    async deleteRule(idx) {
      const r = (sySettingsCache.rules || [])[idx];
      if (!r || !confirm(`确定删除规则组「${r.name}」吗？`)) return;
      sySettingsCache.rules.splice(idx, 1);
      if (sySettingsCache.default_rule === r.name) sySettingsCache.default_rule = '';
      await persistSYSettings('已删除规则组：' + r.name);
      renderSubRulesModal();
    },
    async saveRuleEditor() {
      const name = (document.getElementById('mpRuleName')?.value || '').trim();
      if (!name) return window.toast('请填写规则名称');
      const rule = {
        name,
        description: (document.getElementById('mpRuleDesc')?.value || '').trim(),
        source_priority: document.getElementById('mpRuleSource')?.value || '',
        include: (document.getElementById('mpRuleInclude')?.value || '').trim(),
        exclude: (document.getElementById('mpRuleExclude')?.value || '').trim(),
        priority_tiers: editingTiers.filter(a => a.length > 0).map(a => a.join(' & ')),
        sort_order: ['source', 'free', 'quality', 'seeders', 'size'],
      };
      if (editingRuleIdx >= 0) sySettingsCache.rules[editingRuleIdx] = rule;
      else sySettingsCache.rules.push(rule);
      if (!sySettingsCache.default_rule) sySettingsCache.default_rule = rule.name;
      await persistSYSettings('订阅规则组已保存');
      editingRuleIdx = -1;
      editingTiers = [];
      renderSubRulesModal();
    },
  };

  // Override global loadPlugins so switchTab('plugins') uses categorized drag-drop view
  window.loadPlugins = loadPluginsCategorized;
})();
