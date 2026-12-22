import { DOCUMENT } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { PageOwner } from './page-owner';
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
    TestBed.inject(SessionEnd).end();
    void owner.mine('sandra');
    await settle();
    expect(page.opened).toHaveLength(2);
    expect(owner.takeNote()).toBe(false);
  });
});
