// 在样式生效前确定主题，避免启动时先闪一下浅色。规则与 src/lib/theme.ts 相同。
(function () {
  var mode = 'light';
  try { mode = localStorage.getItem('upa.theme') || mode; } catch (e) { /* 存储不可用时用浅色 */ }
  var dark = mode === 'dark' || (mode === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
})();
