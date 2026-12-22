import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { KeptForOwner, PageOwner } from './page-owner';
import { fakeDocument } from './page-owner.testing';
import { SessionEnd } from './session-end';

describe('PageOwner', () => {
  const setUp = (page: { opened: string[]; at?: string }) => {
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
      session.keep({
        waiting: () => entries,
        end: async (reason) => {
          ends.push(reason);
          if (reason === 'left') entries = 0;
        },
      });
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
