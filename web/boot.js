// Light, dark or as the device has it, before anything is drawn: otherwise the page flashes white.
(() => {
  let theme = 'light';
  try { theme = localStorage.getItem('attic_theme') || theme; } catch { /* a private window */ }
  if (/[?&]in=app\b/.test(location.search)) theme = 'auto'; // the app has its own switch for that
  const dark = theme === 'dark' || (theme === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
  document.getElementById('themeColor').content = dark ? '#0f1420' : '#f5f6fa';
})();
// Safari on an iPhone makes the page larger when one writes in small letters, and leaves it so. This keeps it as it is; pinching still works there.
if (/iPhone|iPad|iPod/.test(navigator.userAgent) || (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)) document.querySelector('meta[name=viewport]').content += ', maximum-scale=1';
