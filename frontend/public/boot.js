// Before the app runs: the person's appearance and language before the first paint, from the mirror that appearance.ts writes
// (FRONTEND-AND-UX §3), and the files of the start page this device opened last, all at once (FRONTEND-AND-UX §1).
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

  // The files of each start page, by number, and those of a language apart. The build writes them here (frontend/scripts/starts.mjs); without
  // a list every page loads its files as it finds them. They are the public code of the app, the same for everyone.
  var lists = /* the lists of the build */ {};
  var asked = {};
  // Called by the app too (core/start-files.ts), once it knows who is signed in. A page and what the features add to it stand in one text.
  window.skLoadStart = function (names, locale) {
    names.split(' ').forEach(function (name) {
      load(name, locale);
      // Whoever is signed in and opens the planner by its address gets its files with the frame, not one after the other.
      if (name === 'shell' && location.pathname === '/plan') load('planner', locale);
    });
  };
  function numbersOf(start, locale) {
    var list = (lists.starts || {})[start];
    return list ? list.all.concat(list[locale] || []) : [];
  }
  // The files of a list, for whoever keeps them (features/safety/alarm-store.ts).
  window.skFilesOf = function (start, locale) {
    return numbersOf(start, locale).map(function (number) {
      return lists.files[number];
    });
  };
  function load(start, locale) {
    numbersOf(start, locale).forEach(function (number) {
      if (asked[number]) return;
      asked[number] = true;
      var file = lists.files[number];
      var link = document.createElement('link');
      if (/\.css$/.test(file)) {
        link.rel = 'preload';
        link.as = 'style';
      } else link.rel = 'modulepreload';
      link.href = file;
      document.head.appendChild(link);
    });
  }
  var start = null;
  try {
    start = localStorage.getItem('sk.start');
  } catch (e) {
    // no storage: the app asks once it knows the start page
  }
  var locale = root.getAttribute('lang');
  if (/^\/(login|demo)?$/.test(location.pathname) && (!start || location.pathname !== '/'))
    window.skLoadStart('login', locale);
  else if (start && !/^\/(login|demo|invite|device|account\/second-factor)(\/|$)/.test(location.pathname)) {
    window.skLoadStart('shell', locale);
    if (location.pathname === '/') window.skLoadStart(start, locale);
  }
})();
