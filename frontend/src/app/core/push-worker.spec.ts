import source from '../../../public/push-worker.js' with { loader: 'text' };

interface Asked {
  request: { method: string; mode: string; url: string };
  respondWith(answer: Promise<unknown>): void;
}

/** The worker of the page, run with a network and a cache of the test. */
function worker(files: Record<string, string>, network: (url: string) => Promise<string>) {
  let answer: ((event: Asked) => void) | undefined;
  const self = {
    location: { origin: 'https://schule.example.ch' },
    addEventListener: (type: string, listener: (event: Asked) => void) => {
      if (type === 'fetch') answer = listener;
    },
  };
  const caches = {
    has: async () => Object.keys(files).length > 0,
    open: async () => ({ match: async (path: string) => files[path] }),
  };
  const asked: string[] = [];
  const fetch = (request: { url: string }) => {
    asked.push(request.url);
    return network(request.url);
  };
  new Function('self', 'caches', 'fetch', 'Response', source)(self, caches, fetch, { error: () => 'error' });
  /** What the worker answers; undefined where it lets the browser ask itself. */
  const ask = async (path: string, mode = 'cors', method = 'GET') => {
    let got: Promise<unknown> | undefined;
    const url = new URL(path, 'https://schule.example.ch').href;
    answer!({ request: { method, mode, url }, respondWith: (a) => (got = a) });
    return got === undefined ? undefined : got.catch(() => 'nobody');
  };
  return { ask, asked };
}

describe('the service worker', () => {
  const app = { '/': 'the app', '/boot.js': 'boot', '/main-0iD8Wet7.js': 'main' };
  const dead = () => Promise.reject(new Error('no network'));

  it('never answers for the server, also without a network', async () => {
    const { ask, asked } = worker(app, dead);
    for (const path of [
      '/api/photos/1',
      '/auth/session',
      '/ical/x.ics',
      '/rpc',
      '/theme.css',
      '/school.json',
      '/logo.png?v=1',
    ])
      for (const mode of ['cors', 'navigate']) expect(await ask(path, mode)).toBeUndefined();
    expect(await ask('/', 'cors', 'POST')).toBeUndefined();
    expect(await ask('https://other.example.ch/x-0iD8Wet7.js')).toBeUndefined();
    expect(await ask('/favicon.svg')).toBeUndefined();
    expect(asked).toEqual([]);
  });

  it('opens the kept app without a network, and nothing where no page has kept one', async () => {
    const offline = worker(app, dead);
    expect(await offline.ask('/attendance', 'navigate')).toBe('the app');
    expect(await offline.ask('/main-0iD8Wet7.js')).toBe('main');
    expect(await offline.ask('/boot.js')).toBe('boot');
    expect(await offline.ask('/chunk-AAAAAAAA.js')).toBe('nobody');
    expect(await worker({}, dead).ask('/attendance', 'navigate')).toBe('nobody');
  });

  it('asks the server first for a page, and does not wait for one that says nothing', async () => {
    vi.useFakeTimers();
    expect(await worker(app, async () => 'new').ask('/', 'navigate')).toBe('new');
    const silent = worker(app, () => new Promise<string>(() => undefined)).ask('/', 'navigate');
    await vi.advanceTimersByTimeAsync(4000);
    expect(await silent).toBe('the app');
    // The scripts of the kept page wait for nothing; those of a page of the server for as long as the page itself.
    const hangs = worker({ ...app, '/kept.js': 'first' }, () => new Promise<string>(() => undefined));
    expect(await hangs.ask('/kept.js')).toBe('first');
    expect(await hangs.ask('/boot.js?kept')).toBe('boot');
    const boot = hangs.ask('/boot.js');
    await vi.advanceTimersByTimeAsync(4000);
    expect(await boot).toBe('boot');
    vi.useRealTimers();
  });
});
