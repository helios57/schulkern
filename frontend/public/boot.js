// Applies the person's appearance and language before the first paint (REQ-CUST-GOV-023,
// FRONTEND-AND-UX §3): the mirror in localStorage that core/appearance/appearance.ts writes. An
// external file, because the strict CSP allows no inline script. Without a mirror (a new device,
// blocked storage) the page starts with the defaults, and the app applies the stored choice as soon
// as WhoAmI has answered.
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
    // An old browser without matchMedia: light.
  }
  var scheme = prefs.scheme === 'light' || prefs.scheme === 'dark' ? prefs.scheme : 'device';
  root.setAttribute('data-scheme', scheme === 'device' ? (dark ? 'dark' : 'light') : scheme);
  root.setAttribute('data-contrast', prefs.contrast === 'high' || (scheme === 'device' && more) ? 'high' : 'normal');
  root.setAttribute('data-text', prefs.text === '112' || prefs.text === '125' ? prefs.text : '100');
  if (['de-CH', 'fr-CH', 'it-CH', 'en'].indexOf(prefs.locale) >= 0) root.setAttribute('lang', prefs.locale);
})();
