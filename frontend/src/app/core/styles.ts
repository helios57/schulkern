/** The stylesheets that are linked or loading, by address. */
const sheets = new Map<string, Promise<void>>();

/**
 * Links the stylesheets of an area (FRONTEND-AND-UX §1): its routes load them with its dictionaries, so the page
 * renders only once it is styled. They come after the primitives (sk.css) and before app.css, whose helpers and print view
 * win. A linked sheet stays. One that does not load fails the navigation like a missing chunk, and the next one asks again.
 */
export async function loadStyles(...hrefs: string[]): Promise<void> {
  await Promise.all(hrefs.map((href) => sheets.get(href) ?? link(href)));
}

function link(href: string): Promise<void> {
  // app.css is the bundle "styles" (angular.json). Without it the sheet would stand last and win over the helpers and the print view.
  const app = document.head.querySelector('link[rel="stylesheet"][href^="styles"]');
  if (!app) return Promise.reject(new Error(`No stylesheet of the app to put ${href} before`));
  const element = document.createElement('link');
  element.rel = 'stylesheet';
  element.href = href;
  const loaded = new Promise<void>((resolve, reject) => {
    element.onload = () => resolve();
    element.onerror = () => {
      element.remove();
      sheets.delete(href);
      reject(new Error(`The stylesheet ${href} did not load`));
    };
  });
  sheets.set(href, loaded);
  document.head.insertBefore(element, app);
  return loaded;
}
