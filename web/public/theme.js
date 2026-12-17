// Apply the saved or system theme before first paint (no light flash). Mirrors src/theme.
// A file rather than an inline script: Warden's Content-Security-Policy refuses those.
try {
  var p = localStorage.getItem('warden.theme')
  var dark = p === 'dark' || (p !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
} catch {
  // No storage: the stylesheet default applies.
}
