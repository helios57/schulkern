// The person's appearance and language before the first paint, from the mirror that appearance.ts writes (FRONTEND-AND-UX §3).
(function () {
  var root = document.documentElement;
  var prefs = {};
  try {
    prefs = JSON.parse(localStorage.getItem('sk.prefs') || '{}') || {};
  } catch (e) {
    prefs = {};
  }
  var dark = false;
  var more = false;
  try {
    dark = matchMedia('(prefers-color-scheme: dark)').matches;
    more = matchMedia('(prefers-contrast: more)').matches;
  } catch (e) {
    // no matchMedia: light
  }
  var scheme = prefs.scheme === 'light' || prefs.scheme === 'dark' ? prefs.scheme : 'device';
  root.setAttribute('data-scheme', scheme === 'device' ? (dark ? 'dark' : 'light') : scheme);
  root.setAttribute('data-contrast', prefs.contrast === 'high' || (scheme === 'device' && more) ? 'high' : 'normal');
  root.setAttribute('data-text', prefs.text === '112' || prefs.text === '125' ? prefs.text : '100');
  if (['de-CH', 'fr-CH', 'it-CH', 'en'].indexOf(prefs.locale) >= 0) root.setAttribute('lang', prefs.locale);
})();
