const state = { tab: 'overview', overview: null };

function setTheme(t) {
  document.documentElement.setAttribute('data-theme', t === 'dark' ? 'dark' : 'light');
}

setTheme(window.matchMedia?.('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');

async function loadOverview() {
  const res = await fetch('./api/overview');
  if (!res.ok) return;
  state.overview = await res.json();
  document.getElementById('brand-project').textContent = state.overview.project || 'Armature';
  document.getElementById('view').innerHTML = '<div class="card">Console initializing…</div>';
}

loadOverview();
