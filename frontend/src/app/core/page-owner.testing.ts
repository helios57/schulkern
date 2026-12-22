/** The document of a test whose location only notes where the page would be loaded anew. */
export function fakeDocument(page: { opened: string[] }): Document {
  const location = { protocol: 'http:', host: 'localhost', assign: (to: string) => page.opened.push(to) };
  return new Proxy(document, {
    get: (target, key) => {
      if (key === 'location') return location;
      const value: unknown = Reflect.get(target, key, target);
      return typeof value === 'function' ? (value as () => unknown).bind(target) : value;
    },
  });
}
