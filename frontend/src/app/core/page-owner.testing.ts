/** The document of a test whose location only notes where the page would be loaded anew ("reload" for the same address). */
export function fakeDocument(page: { opened: string[]; at?: string }): Document {
  const location = {
    protocol: 'http:',
    host: 'localhost',
    pathname: page.at ?? '/somewhere',
    search: '',
    assign: (to: string) => page.opened.push(to),
    reload: () => page.opened.push('reload'),
  };
  return new Proxy(document, {
    get: (target, key) => {
      if (key === 'location') return location;
      const value: unknown = Reflect.get(target, key, target);
      return typeof value === 'function' ? (value as () => unknown).bind(target) : value;
    },
  });
}
