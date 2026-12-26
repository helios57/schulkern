import { DOCUMENT, ErrorHandler, inject } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NavigationError, Router, provideRouter, withNavigationErrorHandler, withRouterConfig } from '@angular/router';
import { NoAnswer } from './auth/auth.service';
import { I18n } from './i18n/i18n';
import { KEEPS_PART, NavigationNote } from './navigation-note';
import { NotOpened } from './not-opened';
import { TooLate } from './page-owner';
import { SessionEnd } from './session-end';
import { LossSheet } from './shell/loss.sheet';
import { shellDictionary } from './shell/shell.i18n';
import { Unsaved } from './unsaved';

const GONE = new TypeError('Failed to fetch dynamically imported module: http://localhost/chunk-A.js');

describe('NavigationNote', () => {
  /** A page of the app whose index names `own`; the server's index names `served`, or cannot be asked. */
  const setUp = (own = 'main-1.js', served: string | null = own) => {
    const opened: string[] = [];
    const handled: unknown[] = [];
    const module = document.createElement('script');
    module.setAttribute('type', 'module');
    module.setAttribute('src', own);
    const page = new Proxy(document, {
      get: (target, key) => {
        if (key === 'location') return { assign: (to: string) => opened.push(to), pathname: '/', search: '' };
        if (key === 'querySelector')
          return (selector: string) => (selector.startsWith('script') ? module : document.querySelector(selector));
        const value: unknown = Reflect.get(target, key, target);
        return typeof value === 'function' ? (value as () => unknown).bind(target) : value;
      },
    });
    vi.spyOn(window, 'fetch').mockImplementation(async () => {
      if (served === null) throw new TypeError('Failed to fetch');
      return new Response(`<script src="${served}" type="module"></script>`);
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter(
          [
            { path: 'here', children: [] },
            { path: 'there', children: [] },
            { path: 'gone', loadComponent: () => Promise.reject(GONE) },
          ],
          withNavigationErrorHandler((event) => inject(NavigationNote).failed(event)),
          withRouterConfig({ resolveNavigationPromiseOnError: true }),
        ),
        { provide: DOCUMENT, useValue: page },
        { provide: ErrorHandler, useValue: { handleError: (e: unknown) => handled.push(e) } },
      ],
    });
    const why = TestBed.inject(NavigationNote);
    return {
      why,
      opened,
      handled,
      failed: (error: unknown, to = '/health') => why.failed(new NavigationError(1, to, error)),
    };
  };
  const settle = async () => {
    for (let i = 0; i < 30; i++) await Promise.resolve();
  };
  afterEach(() => vi.restoreAllMocks());

  it('answers whether a page opened, and takes the note back with the next try', async () => {
    const { why } = setUp();
    await expect(why.goTo('/gone')).resolves.toBe(false);
    expect(why.note()).toEqual({ why: 'failed', to: '/gone' });
    await expect(why.goTo('/here')).resolves.toBe(true);
    expect(why.note()).toBeNull();
    // The page she is on already is open.
    await expect(why.goTo('/here')).resolves.toBe(true);
    expect(TestBed.inject(Router).url).toBe('/here');
  });

  it('tells a missing connection, a failure and a defect apart', async () => {
    const { why, failed, handled, opened } = setUp();
    failed(new NoAnswer('/auth/session'));
    expect(why.note()?.why).toBe('offline');
    failed(GONE);
    await settle();
    expect([why.note()?.why, handled, opened]).toEqual(['failed', [], []]);
    const defect = new Error('x is undefined');
    failed(defect);
    expect([why.note()?.why, handled]).toEqual(['failed', [defect]]);
  });

  it('says that there is no connection when a file is missing and the server cannot be asked either', async () => {
    const { why, failed } = setUp('main-1.js', null);
    failed(GONE);
    await settle();
    expect(why.note()?.why).toBe('offline');
  });

  it('loads the page of a new version, but asks first when something typed would be lost', async () => {
    const { why, failed, opened } = setUp('main-1.js', 'main-2.js');
    failed(GONE);
    await vi.waitUntil(() => opened.length > 0);
    expect(opened).toEqual(['/health']);

    let answer: (go: boolean) => void = () => undefined;
    TestBed.inject(Unsaved).watch(() => new Promise((resolve) => (answer = resolve)));
    failed(GONE, '/plan');
    await vi.waitUntil(() => why.note()?.why === 'version');
    answer(false);
    await settle();
    expect([opened, why.note()]).toEqual([['/health'], { why: 'version', to: '/plan' }]);
    const again = why.again(why.note()!);
    answer(true);
    await again;
    expect(opened).toEqual(['/health', '/plan']);
  });

  it('asks before a full load loses what waits to be sent', async () => {
    const { why, failed, opened } = setUp();
    const end = TestBed.inject(SessionEnd);
    const ended: string[] = [];
    end.keep({ waiting: () => 2, end: async (reason) => void ended.push(reason) }, LossSheet);
    failed(GONE);
    await settle();
    for (const lose of [false, true]) {
      const again = why.again(why.note()!);
      await vi.waitUntil(() => end.question() !== undefined);
      expect([opened, ended]).toEqual([[], []]);
      end.question()!.answer(lose);
      await again;
    }
    // Nothing is left that the browser would ask about once more; her session goes on.
    expect([opened, ended, end.ended]).toEqual([['/health'], ['left'], false]);
  });

  it('only offers the new version when a part of the open page is gone, and loads that page when she says so', async () => {
    const { why, opened } = setUp('main-1.js', 'main-2.js');
    await why.goTo('/here');
    why.partFailed(GONE);
    await vi.waitUntil(() => why.note()?.why === 'version');
    await settle();
    expect([opened, why.note()]).toEqual([[], { why: 'version', to: '/here', part: true }]);
    await why.again(why.note()!);
    expect(opened).toEqual(['/here']);
    why.partAsked();
    expect(why.note()).toBeNull();
    // What is said of a page stays.
    await why.goTo('/gone');
    why.partAsked();
    expect(why.note()?.to).toBe('/gone');
  });

  it('takes what is said of a part along when the ended action itself leaves the page, and only then', async () => {
    const { why } = setUp('main-1.js', null);
    await why.goTo('/here');
    why.partFailed(new TooLate());
    const note = why.note();
    await expect(why.goTo('/there', { info: KEEPS_PART })).resolves.toBe(true);
    expect([TestBed.inject(Router).url, why.note()]).toEqual(['/there', note]);
    await why.goTo('/here');
    expect(why.note()).toBeNull();
    // What is said of a page goes with every navigation.
    await why.goTo('/gone');
    await why.goTo('/there', { info: KEEPS_PART });
    expect(why.note()).toBeNull();
  });

  it('says the same failure once more as news: the note is a new element', async () => {
    const { why } = setUp('main-1.js', null);
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    const fixture = TestBed.createComponent(NotOpened);
    const alert = async () => {
      await fixture.whenStable();
      return (fixture.nativeElement as HTMLElement).querySelector('[role="alert"]');
    };
    why.partFailed(new TooLate());
    const first = await alert();
    why.partAsked();
    why.partFailed(new TooLate());
    const second = await alert();
    expect(second!.textContent).toBe(first!.textContent);
    expect(second).not.toBe(first);
  });

  it('tells for a part, too, whether the file is gone, the network is away or slow, or it is a defect', async () => {
    const { why, handled } = setUp();
    why.partFailed(GONE);
    await settle();
    expect(why.note()?.why).toBe('failed');
    why.partFailed(new TooLate());
    expect([why.note()?.why, handled]).toEqual(['offline', []]);
    const defect = new Error('x is undefined');
    why.partFailed(defect);
    expect([why.note()?.why, handled]).toEqual(['failed', [defect]]);
  });

  it('leads to the sign-in after a session that ended, whatever page was asked for', async () => {
    const { failed, opened } = setUp('main-1.js', 'main-2.js');
    TestBed.inject(SessionEnd).end();
    failed(GONE, '/health/emergency');
    await vi.waitUntil(() => opened.length === 1);
    failed(GONE, '/login');
    await vi.waitUntil(() => opened.length === 2);
    expect(opened).toEqual(['/', '/login']);
  });

  it('shows the way on where the page behind it has none, and goes once the connection is back', async () => {
    const { why, failed } = setUp();
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    const fixture = TestBed.createComponent(NotOpened);
    const el = fixture.nativeElement as HTMLElement;
    const at = (id: string) => el.querySelector(`[data-e2e="${id}"]`);
    fixture.componentRef.setInput('connected', false);
    failed(new NoAnswer('/auth/session'));
    await fixture.whenStable();
    expect(at('shell.notOpened.why')?.textContent).toContain('Diese Seite braucht eine Verbindung.');
    expect(at('shell.notOpened.again')).toBeNull();
    fixture.componentRef.setInput('onward', true);
    await fixture.whenStable();
    expect(at('shell.notOpened.again')?.textContent?.trim()).toBe('Nochmals öffnen');
    fixture.componentRef.setInput('connected', true);
    await fixture.whenStable();
    expect([at('shell.notOpened'), why.note()]).toEqual([null, null]);
  });
});
