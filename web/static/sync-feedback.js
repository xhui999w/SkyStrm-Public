// Shared status and scope preview for the two sync panels.
const syncFeedback = (() => {
  const byId = id => document.getElementById(id);
  const names = { idle: '待运行', ready: '就绪', running: '运行中', success: '已完成', failed: '失败' };
  let saved = '';
  let busy = '';

  function status(id, state, message) {
    const target = byId(id);
    const label = document.createElement('strong');
    label.textContent = names[state] || state || names.idle;
    const detail = document.createElement('span');
    detail.textContent = message;
    target.dataset.state = state;
    target.replaceChildren(label, detail);
  }

  function refresh() {
    const form = readFullSyncForm();
    const pending = Boolean(saved && saved !== JSON.stringify(form));
    panel.dataset.dirty = pending ? 'yes' : 'no';
    for (const button of document.querySelectorAll('#tab-sync-hub .sky-reset')) button.disabled = Boolean(busy);
    const hint = byId('fsScopeState');
    hint.textContent = !saved ? '正在读取配置' : pending ? '有更改 · 待保存' : !form.local_dir ? '待选择目录' : '已保存';
    hint.dataset.pending = pending ? 'yes' : 'no';
    byId('fsSource').textContent = '#' + form.account_id + ' · ' + fmtDirDisplay(form.remote_path, form.remote_cid);
    byId('fsDestination').textContent = form.local_dir || '尚未选择本地目录';
    byId('fsCleanupNote').textContent = form.delete_orphans
      ? '全量同步后，删除本库中已跟踪、云端已不存在的 STRM。不删除网盘原片。'
      : '全量同步后保留本地孤儿 STRM。此选项不影响增量删除事件。';
    const reason = busy ? '同步任务正在运行' : !form.local_dir ? '请先选择本地目录'
      : !saved || pending ? '请先保存全量同步配置' : '';
    for (const id of ['btnRunFull', 'btnRunInc']) {
      byId(id).disabled = Boolean(reason);
      byId(id).title = reason;
    }
    byId('btnRunFull').textContent = busy === 'full' ? '全量同步中…' : '开始全量同步';
    byId('btnRunInc').textContent = busy === 'inc' ? '增量同步中…' : '开始增量同步';
    return !reason;
  }

  const panel = document.querySelector('#tab-sync-hub .sync-panel-full');
  for (const event of ['input', 'change', 'click', 'keyup']) {
    panel.addEventListener(event, () => { if (saved) refresh(); });
  }
  return {
    status, refresh,
    pending() { return Boolean(saved && saved !== JSON.stringify(readFullSyncForm())); },
    remember(form) { saved = JSON.stringify(form); refresh(); },
    busy(kind) { busy = kind; refresh(); }
  };
})();
