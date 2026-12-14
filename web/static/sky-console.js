function skyJumpRecords() {
  const panel = document.querySelector('#tab-sync-hub .sync-panel-rec');
  panel.focus({ preventScroll: true });
  panel.scrollIntoView({ block: 'start' });
}

(() => {
  const app = document.getElementById('appView');
  const menu = document.getElementById('skyMenu');
  const search = document.getElementById('skySearch');
  const nav = document.getElementById('skyNav');
  const sections = Array.from(nav.querySelectorAll('.nav-section'));
  const mobile = matchMedia('(max-width: 860px)');

  function toggle(open) {
    app.classList.toggle('sky-open', open);
    menu.setAttribute('aria-expanded', String(open));
    if (open) search.focus();
  }
  function filter() {
    const key = search.value.trim().toLowerCase();
    nav.classList.toggle('sky-filtering', Boolean(key));
    let matches = 0;
    for (const section of sections) {
      const heading = section.querySelector('.nav-group-head')?.textContent || '';
      let count = 0;
      for (const link of section.querySelectorAll('.nav-item')) {
        const hit = (heading + ' ' + link.textContent).toLowerCase().includes(key);
        link.classList.toggle('sky-miss', !hit);
        if (hit) count++;
      }
      matches += count;
      section.classList.toggle('sky-miss', !count);
    }
    document.getElementById('skyNoMatch').hidden = matches !== 0;
  }
  menu.addEventListener('click', () => toggle(!app.classList.contains('sky-open')));
  mobile.addEventListener('change', () => toggle(false));
  search.addEventListener('input', filter);
  search.addEventListener('keydown', e => {
    if (e.key === 'Enter' && search.value.trim()) {
      e.preventDefault();
      nav.querySelector('.nav-item:not(.sky-miss)')?.click();
    }
  });
  nav.addEventListener('click', e => {
    if (!e.target.closest('.nav-item')) return;
    if (search.value) { search.value = ''; filter(); }
    toggle(false);
    if (mobile.matches) menu.focus();
  });
  document.addEventListener('keydown', e => {
    if (app.classList.contains('hidden') || document.querySelector('dialog[open]')) return;
    if (e.key === 'Escape' && document.activeElement === search && search.value) {
      e.preventDefault();
      search.value = '';
      filter();
    } else if (e.key === 'Escape' && app.classList.contains('sky-open')) {
      toggle(false);
      menu.focus();
    } else if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === 'k') {
      e.preventDefault();
      if (mobile.matches) toggle(true);
      search.focus();
      search.select();
    }
  });
})();
