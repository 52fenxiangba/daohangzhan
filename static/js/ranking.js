(() => {
  const board = document.querySelector('.rank-board-list');
  const selectors = board ? ['.rank-board-list'] : ['.rank-list', '.heat-lines'];
  if (!selectors.some(s => document.querySelector(s))) return;
  const query = new URLSearchParams(location.search).get('type');
  const mode = board ? (['month', 'total', 'week', 'yesterday', 'growth'].includes(query) ? query : 'today') : 'home';
  let etag = '', busy = false;
  async function refresh() {
    if (document.hidden || busy) return;
    busy = true;
    try {
      const res = await fetch('/api/ranking?type=' + mode, {
        cache: 'no-store', headers: etag ? {'If-None-Match': etag} : {}
      });
      if (!res.ok) return;
      const fragment = document.createElement('template');
      fragment.innerHTML = await res.text();
      for (const selector of selectors) {
        const next = fragment.content.querySelector(selector);
        const old = document.querySelector(selector);
        if (old && next && !old.isEqualNode(next)) old.replaceWith(next);
      }
      etag = res.headers.get('ETag');
    } catch { /* Keep the last successful result until the next poll. */ }
    finally { busy = false; }
  }
  setInterval(refresh, 5000);
  document.addEventListener('visibilitychange', refresh);
  window.addEventListener('pageshow', e => { if (e.persisted) refresh(); });
})();
