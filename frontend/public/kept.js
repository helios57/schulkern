// The first script of a page that this device has kept and opens because no server answered (features/safety/alarm-store.ts): a network that hangs says nothing
// for minutes, and somebody waits for the list of an alarm. What the app asks before it shows anything gets a limit here (the page itself has waited for the server already), so the normal start needs
// none. Once something is shown, the page asks as long as it takes: on a slow network the answer is the way back to the school.
(function () {
  var LIMIT_MS = 1000;
  var FIRST = /^\/(school\.json|auth\/(session|refresh))$/;
  var real = window.fetch;
  window.fetch = function (input, init) {
    var url = new URL(input instanceof Request ? input.url : input, location.href);
    var sent = real.call(window, input, init);
    if (url.origin !== location.origin || !FIRST.test(url.pathname) || document.querySelector('main')) return sent;
    return new Promise(function (resolve, reject) {
      var late = setTimeout(function () {
        reject(new TypeError('no answer in time'));
      }, LIMIT_MS);
      sent.then(resolve, reject).finally(function () {
        clearTimeout(late);
      });
    });
  };
})();
