/**
 * The document of a test whose location only notes where the page would be loaded anew ("reload" for the same address). Its local storage is its
 * own: the browser's is shared with the tests of the other files.
 */
export function fakeDocument(page: { opened: string[]; at?: string; stored?: Map<string, string> }): Document {
  const location = {
    protocol: 'http:',
    host: 'localhost',
    pathname: page.at ?? '/somewhere',
    search: '',
    assign: (to: string) => page.opened.push(to),
    reload: () => page.opened.push('reload'),
  };
  const stored = page.stored ?? new Map<string, string>();
  const localStorage = {
    getItem: (key: string) => stored.get(key) ?? null,
    setItem: (key: string, value: string) => void stored.set(key, value),
    removeItem: (key: string) => void stored.delete(key),
  };
  const view = new Proxy(window, {
    get: (target, key) => {
      if (key === 'localStorage') return localStorage;
      const value: unknown = Reflect.get(target, key, target);
      return typeof value === 'function' && !/^[A-Z]/.test(String(key)) ? (value as () => unknown).bind(target) : value;
    },
  });
  return new Proxy(document, {
    get: (target, key) => {
      if (key === 'location') return location;
      if (key === 'defaultView') return view;
      const value: unknown = Reflect.get(target, key, target);
      return typeof value === 'function' ? (value as () => unknown).bind(target) : value;
    },
  });
}
