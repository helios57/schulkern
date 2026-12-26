import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { KeptForOwner, PageOwner, SERVER_WAIT_MS } from './page-owner';
import { fakeDocument } from './page-owner.testing';
import { SessionEnd } from './session-end';
import { LossSheet } from './shell/loss.sheet';

describe('PageOwner', () => {
  const setUp = (page: { opened: string[]; at?: string; stored?: Map<string, string> }) => {
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: DOCUMENT, useValue: fakeDocument(page) }],
    });
    return TestBed.inject(PageOwner);
  };
  const settle = async () => {
    for (let i = 0; i < 20; i++) await Promise.resolve();
  };
  afterEach(() => sessionStorage.clear());

  it('says with every request whose page asks, and ends the page when the cookies are another person’s', async () => {
    const page = { opened: [] as string[] };
    const owner = setUp(page);
    const sent: (string | null)[] = [];
    let conflict = '';
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (_, init) => {
      sent.push(new Headers(init?.headers).get('X-Schulkern-Account'));
      return conflict ? Response.json({ error: conflict }, { status: 409 }) : Response.json({});
    });
    try {
      await owner.fetch('/auth/session');
      owner.claim('mirjam');
      owner.claim('sandra');
      await owner.fetch('/auth/password', { method: 'POST', headers: { Accept: 'application/json' } });
      expect(sent).toEqual([null, 'mirjam']);
      // Another conflict is the caller's to tell.
      conflict = 'something';
      expect((await owner.fetch('/auth/password', { method: 'POST' })).status).toBe(409);
      expect(page.opened).toEqual([]);
      conflict = 'other_account';
      let answered = false;
      void owner.fetch('/auth/password', { method: 'POST' }).then(() => (answered = true));
      await vi.waitUntil(() => page.opened.length > 0);
      expect(page.opened).toEqual(['/']);
      expect(answered).toBe(false);
    } finally {
      fetched.mockRestore();
    }
  });

  it('stops waiting for a slow answer, but not the request: a late "another person" still ends the page', async () => {
    vi.useFakeTimers();
    const page = { opened: [] as string[] };
    const owner = setUp(page);
    owner.claim('mirjam');
    let answer: (response: Response) => void = () => undefined;
    const signals: unknown[] = [];
    const fetched = vi.spyOn(window, 'fetch').mockImplementation((_, init) => {
      signals.push(init?.signal);
      return new Promise((resolve) => (answer = resolve));
    });
    try {
      let failed = false;
      void owner.fetch('/auth/refresh', { method: 'POST' }, 3000).catch(() => (failed = true));
      await vi.advanceTimersByTimeAsync(2999);
      expect(failed).toBe(false);
      await vi.advanceTimersByTimeAsync(1);
      expect([failed, signals]).toEqual([true, [undefined]]);
      answer(Response.json({ error: 'other_account' }, { status: 409 }));
      await vi.waitUntil(() => page.opened.length > 0);
      expect(page.opened).toEqual(['/']);
    } finally {
      fetched.mockRestore();
      vi.useRealTimers();
    }
  });

  it('sends a sign-out that did not arrive before anything else, from any tab, and signs nobody in before that', async () => {
    const page = { opened: [] as string[], stored: new Map<string, string>() };
    const owner = setUp(page);
    owner.claim('mirjam');
    const sent: string[] = [];
    let network = false;
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path, init) => {
      if (!network) throw new TypeError('Failed to fetch');
      sent.push(`${String(path)} ${new Headers(init?.headers).get('X-Schulkern-Account')}`);
      return new Response(null, { status: 204 });
    });
    try {
      await expect(owner.signOut()).rejects.toThrow();
      // The page was closed, or this is another tab.
      TestBed.resetTestingModule();
      const next = setUp(page);
      await expect(next.fetch('/auth/magic-link/confirm', { method: 'POST' })).rejects.toThrow();
      expect(sent).toEqual([]);
      network = true;
      await next.fetch('/auth/session');
      await next.fetch('/auth/session');
      expect(sent).toEqual(['/auth/logout mirjam', '/auth/session null', '/auth/session null']);
      // Nothing is due any more: the network that comes and goes signs nobody out.
      window.dispatchEvent(new Event('online'));
      await settle();
      expect(sent).toHaveLength(3);
    } finally {
      fetched.mockRestore();
    }
  });

  it('ends the session of every other tab of hers when she signs out in one, and of nobody else', () => {
    const owner = setUp({ opened: [] });
    owner.claim('mirjam');
    const end = TestBed.inject(SessionEnd);
    const kept: string[] = [];
    end.keep({ waiting: () => 0, end: async (reason) => void kept.push(reason) }, LossSheet);
    const hear = (newValue: string | null) =>
      window.dispatchEvent(new StorageEvent('storage', { key: 'schulkern.sign-out', newValue }));
    hear('sandra');
    hear(null);
    expect(end.ended).toBe(false);
    hear('mirjam');
    // What waits to be sent in this tab stays for her.
    expect([end.ended, kept]).toEqual([true, ['ended']]);
  });

  it('forgets a sign-out that another tab has sent: whoever signed in since stays signed in', async () => {
    const stored = new Map<string, string>();
    const owner = setUp({ opened: [], stored });
    owner.claim('mirjam');
    const paths: string[] = [];
    let network = false;
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path) => {
      if (!network) throw new TypeError('Failed to fetch');
      paths.push(String(path));
      return Response.json({});
    });
    try {
      await expect(owner.signOut()).rejects.toThrow();
      expect(owner.signOutDue).toBe(true);
      // This tab slept; the other one has sent it, and she has signed in again there.
      stored.clear();
      network = true;
      window.dispatchEvent(new Event('online'));
      await owner.fetch('/auth/session');
      expect([owner.signOutDue, paths]).toEqual([false, ['/auth/session']]);
    } finally {
      fetched.mockRestore();
    }
  });

  it('lets somebody sign in although the sign-out before is never answered, and forgets it then', async () => {
    vi.useFakeTimers();
    const stored = new Map([['schulkern.sign-out', 'mirjam']]);
    const owner = setUp({ opened: [], stored });
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path, init) => {
      if (path !== '/auth/logout') return Response.json({ id: 'sandra' });
      return new Promise((_, reject) =>
        init!.signal!.addEventListener('abort', () => reject(new DOMException('', 'AbortError'))),
      );
    });
    try {
      let refused = false;
      void owner.fetch('/auth/session').catch(() => (refused = true));
      let signedIn = false;
      void owner.fetch('/auth/password/verify', { method: 'POST' }).then(() => (signedIn = true));
      await vi.advanceTimersByTimeAsync(SERVER_WAIT_MS);
      expect([refused, signedIn, owner.signOutDue]).toEqual([true, true, true]);
      owner.claim('sandra');
      expect([owner.signOutDue, stored.size]).toEqual([false, 0]);
    } finally {
      fetched.mockRestore();
      vi.useRealTimers();
    }
  });

  it('remembers a sign-out itself when the browser stores nothing', async () => {
    const stored = new Map<string, string>();
    vi.spyOn(stored, 'set').mockImplementation(() => {
      throw new DOMException('', 'QuotaExceededError');
    });
    const owner = setUp({ opened: [], stored });
    owner.claim('mirjam');
    const fetched = vi.spyOn(window, 'fetch').mockRejectedValue(new TypeError('Failed to fetch'));
    await expect(owner.signOut()).rejects.toThrow();
    expect(owner.signOutDue).toBe(true);
    fetched.mockResolvedValue(new Response(null, { status: 204 }));
    await owner.fetch('/auth/session');
    expect(owner.signOutDue).toBe(false);
    fetched.mockRestore();
  });

  it('waits three seconds for a silent server, then the sign-out stays due and the page goes on', async () => {
    vi.useFakeTimers();
    const owner = setUp({ opened: [] });
    owner.claim('mirjam');
    const fetched = vi
      .spyOn(window, 'fetch')
      .mockImplementation(
        (_, init) =>
          new Promise((_resolve, reject) =>
            init!.signal!.addEventListener('abort', () => reject(new DOMException('', 'AbortError'))),
          ),
      );
    try {
      let failed = false;
      void owner.signOut().catch(() => (failed = true));
      await vi.advanceTimersByTimeAsync(SERVER_WAIT_MS - 1);
      expect(failed).toBe(false);
      await vi.advanceTimersByTimeAsync(1);
      expect([failed, owner.signOutDue]).toEqual([true, true]);
    } finally {
      fetched.mockRestore();
      vi.useRealTimers();
    }
  });

  it('sends it by itself when the network is back, and takes another person’s cookies for an answer', async () => {
    const stored = new Map<string, string>();
    const owner = setUp({ opened: [], stored });
    owner.claim('mirjam');
    let network = false;
    const paths: string[] = [];
    const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path) => {
      if (!network) throw new TypeError('Failed to fetch');
      paths.push(String(path));
      return Response.json({ error: 'other_account' }, { status: 409 });
    });
    try {
      await expect(owner.signOut()).rejects.toThrow();
      network = true;
      window.dispatchEvent(new Event('online'));
      // Whoever asks at the same moment waits for the one that is on its way.
      void owner.fetch('/auth/session');
      expect(stored.size).toBe(1);
      await vi.waitUntil(() => stored.size === 0);
      await vi.waitUntil(() => paths.length === 2);
      expect(paths).toEqual(['/auth/logout', '/auth/session']);
    } finally {
      fetched.mockRestore();
    }
  });

  it('reloads where the new address is the one it stands at: the browser loads nothing for another fragment', async () => {
    const page = { opened: [] as string[], at: '/login' };
    const owner = setUp(page);
    owner.claim('mirjam');
    void owner.mine('sandra', '/login#token');
    await settle();
    expect(page.opened).toEqual(['reload']);
  });

  it('leaves a word for the next page only when something was still going on', async () => {
    const page = { opened: [] as string[] };
    const owner = setUp(page);
    owner.claim('mirjam');
    void owner.mine('sandra');
    await settle();
    expect(owner.takeNote()).toBe(true);
    expect(owner.takeNote()).toBe(false);
    // Signed out first: whoever comes next needs no word about it.
    owner.claim('mirjam');
    void TestBed.inject(SessionEnd).end();
    void owner.mine('sandra');
    await settle();
    expect(page.opened).toHaveLength(2);
    expect(owner.takeNote()).toBe(false);
  });

  describe('while entries of the owner wait that nobody else has', () => {
    const waiting = (page: { opened: string[] }) => {
      const owner = setUp(page);
      const session = TestBed.inject(SessionEnd);
      const ends: string[] = [];
      let entries = 3;
      const end = async (reason: string) => {
        ends.push(reason);
        if (reason === 'left') entries = 0;
      };
      session.keep({ waiting: () => entries, end }, LossSheet);
      owner.claim('beat', 'Beat Zimmermann');
      const went = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
      return { owner, session, ends, went };
    };

    it('asks the other person, and gives them up only when she says so', async () => {
      const page = { opened: [] as string[] };
      const { owner, session, ends } = waiting(page);
      void owner.mine('sandra', '/');
      await settle();
      expect(session.question()).toMatchObject({ entries: 3, whose: 'Beat Zimmermann' });
      expect(page.opened).toEqual([]);
      session.question()!.answer(true);
      await vi.waitUntil(() => page.opened.length > 0);
      expect(ends).toEqual(['left']);
      expect(session.question()).toBeUndefined();
    });

    it('signs her out again when she keeps them, and says it to the page on which she signed in', async () => {
      const page = { opened: [] as string[] };
      const { owner, session, ends } = waiting(page);
      const asked: string[] = [];
      const fetched = vi.spyOn(window, 'fetch').mockImplementation(async (path) => {
        asked.push(String(path));
        return Response.json({});
      });
      try {
        const signIn = owner.mine('sandra', '/');
        await settle();
        session.question()!.answer(false);
        await expect(signIn).rejects.toBeInstanceOf(KeptForOwner);
        expect(asked).toEqual(['/auth/logout']);
        expect(ends).toEqual([]);
        expect(page.opened).toEqual([]);
        // The same person goes on.
        await owner.mine('beat', '/');
      } finally {
        fetched.mockRestore();
      }
    });

    it('goes to the login page and leaves the other session alone when she signed in beside this page', async () => {
      const page = { opened: [] as string[] };
      const { owner, session, ends, went } = waiting(page);
      const fetched = vi.spyOn(window, 'fetch');
      void owner.mine('sandra');
      await settle();
      session.question()!.answer(false);
      await vi.waitUntil(() => went.mock.calls.length > 0);
      expect(went.mock.calls[0]![0]).toBe('/login');
      expect(ends).toEqual(['ended']);
      expect(fetched).not.toHaveBeenCalled();
      fetched.mockRestore();
    });

    it('asks nobody when the shared tablet is itself again: the login page says what waits', async () => {
      const page = { opened: [] as string[] };
      const { owner, session, ends, went } = waiting(page);
      void owner.mine('device:0198');
      await vi.waitUntil(() => went.mock.calls.length > 0);
      expect(session.question()).toBeUndefined();
      expect(ends).toEqual(['ended']);
      expect(page.opened).toEqual([]);
    });
  });
});
