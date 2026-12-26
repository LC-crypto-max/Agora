(() => {
  'use strict';
  try {
    const root = document.documentElement;
    let theme = '';
    try {
      const saved = localStorage.getItem('agora:theme');
      if (saved === 'dark' || saved === 'light') {
        theme = saved;
      }
    } catch {}
    if (!theme && (root.dataset.theme === 'dark' || root.dataset.theme === 'light')) {
      theme = root.dataset.theme;
    }
    if (!theme && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) {
      theme = 'dark';
    }
    if (theme === 'dark' || theme === 'light') {
      root.dataset.theme = theme;
      const secure = window.location.protocol === 'https:' ? '; Secure' : '';
      document.cookie = `agora_theme=${theme}; path=/; max-age=31536000; SameSite=Lax${secure}`;
      const meta = document.querySelector('meta[name="theme-color"]');
      if (meta) {
        meta.setAttribute('content', theme === 'dark' ? '#0b1120' : '#2446c8');
      }
    }
  } catch {}
})();
