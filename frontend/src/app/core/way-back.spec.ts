import { Component, inject, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NavigationEnd, Router, RouterLink, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { shellDictionary } from './shell/shell.i18n';
import { Icon } from '../ui/icon';
import { BackLink } from './back-link';
import { I18n } from './i18n/i18n';
import { WayBack } from './way-back';

@Component({ selector: 'sk-test-list', template: '<h1>List</h1>{{ filter() }}' })
class List {
  readonly filter = signal('all');
  /** Another view of the page, with a name of its own. */
  readonly week = signal(false);
  constructor() {
    const wayBack = inject(WayBack);
    wayBack.keep('list.filter', this.filter);
    wayBack.call(() => (this.week() ? 'Week' : ''));
  }
}

@Component({
  selector: 'sk-test-detail',
  imports: [BackLink, Icon, RouterLink],
  template: `<h1>Detail</h1>
    <a sk-back routerLink="/above" [queryParams]="{ epoch: 3 }" id="back">Above</a>
    <a routerLink="/list" id="link"><sk-icon name="people" />List</a>`,
})
class Detail {}

// REQ-TECH-RPC-008 (UJ-02.S110, E105, issue 432)
describe('WayBack', () => {
  let main: HTMLElement;
  let end: () => void;
  let view: string;
  let harness: RouterTestingHarness;
  let wayBack: WayBack;
  const router = () => TestBed.inject(Router);

  beforeEach(async () => {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'list', component: List },
          { path: 'detail/:id', component: Detail },
          { path: '**', children: [] },
        ]),
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('shell', shellDictionary);
    harness = await RouterTestingHarness.create();
    main = harness.fixture.nativeElement as HTMLElement;
    document.body.append(main);
    // The scrolled content of the page: only the place counts here.
    let place = 0;
    Object.defineProperty(main, 'scrollTop', { get: () => place, configurable: true });
    main.scrollTo = ((_x: number, y: number) => (place = y)) as unknown as typeof main.scrollTo;
    view = 'teacher';
    wayBack = TestBed.inject(WayBack);
    end = wayBack.begin(
      () => main,
      () => view,
    );
  });

  afterEach(() => {
    end();
    main.remove();
  });

  const go = async (url: string) => {
    await harness.navigateByUrl(url);
    wayBack.land(main);
  };
  const click = async (id: string) => {
    const done = new Promise<void>((resolve) => {
      const sub = router().events.subscribe((e) => {
        if (!(e instanceof NavigationEnd)) return;
        sub.unsubscribe();
        resolve();
      });
    });
    main.querySelector<HTMLElement>(`#${id}`)!.click();
    await done;
    await harness.fixture.whenStable();
    wayBack.land(main);
  };
  const list = () => harness.routeDebugElement!.componentInstance as List;

  /** The list of epoch 2 with a filter, scrolled down. */
  const leftList = async () => {
    await go('/list?epoch=2');
    list().filter.set('wood');
    main.scrollTo(0, 640);
  };

  const arrow = () => main.querySelector('#back')!.textContent!.trim();

  it('goes back to the page she came from, by its name and as she left it: address, choices and place', async () => {
    await leftList();
    await go('/detail/1');
    expect(main.scrollTop).toBe(0);
    expect(arrow()).toBe('List');
    await click('back');
    expect(router().url).toBe('/list?epoch=2');
    expect(list().filter()).toBe('wood');
    expect(main.scrollTop).toBe(640);
    // The way back of the list does not lead to the detail again.
    expect(wayBack.from()).toBe('');
  });

  it('goes back without the arrow when she is done, but only to the page she came from', async () => {
    await go('/list?q=ada');
    main.scrollTo(0, 240);
    await go('/detail/1');
    expect(wayBack.back('/other')).toBe(false);
    expect(router().url).toBe('/detail/1');
    expect(wayBack.back('/list')).toBe(true);
    await harness.fixture.whenStable();
    expect(router().url).toBe('/list?q=ada');
    wayBack.land(main);
    expect(main.scrollTop).toBe(240);
    // She is where she started: there is nothing to go back to.
    expect(wayBack.back('/list')).toBe(false);
  });

  it('names the view the page showed', async () => {
    await go('/list');
    list().week.set(true);
    await go('/detail/1');
    expect(arrow()).toBe('Week');
  });

  it('does not lead round in a circle: a page she opens again has the way back it had', async () => {
    await leftList();
    await go('/detail/1');
    await go('/detail/1/edit');
    await go('/detail/1');
    expect(arrow()).toBe('List');
    await click('back');
    expect(router().url).toBe('/list?epoch=2');
    expect(main.scrollTop).toBe(640);
  });

  it('does not come back to a form that was left by saving it', async () => {
    await leftList();
    await go('/new');
    await router().navigateByUrl('/detail/7', { replaceUrl: true });
    await harness.fixture.whenStable();
    expect(arrow()).toBe('List');
  });

  it('is the link to the page above when the page was opened directly', async () => {
    await go('/detail/1');
    expect(arrow()).toBe('Above');
    await click('back');
    expect(router().url).toBe('/above?epoch=3');
    expect(main.scrollTop).toBe(0);
  });

  it('has a word for a page without a heading', async () => {
    await go('/other');
    await go('/detail/1');
    expect(arrow()).toBe('Zurück');
    await go('/');
    await go('/detail/2');
    expect(arrow()).toBe('Start');
  });

  it('leaves every other link alone: the page starts again', async () => {
    await leftList();
    await go('/detail/1');
    await click('link');
    expect(router().url).toBe('/list');
    expect(list().filter()).toBe('all');
    expect(main.scrollTop).toBe(0);
  });

  // UJ-11.S70, issue 509: the page of a notice only leads on.
  it('leads past a page that only led on, to its list as she left it, also into another view', async () => {
    await go('/notifications');
    main.scrollTo(0, 120);
    await go('/notifications/1');
    expect(wayBack.toNotices()).toBe(false);
    wayBack.pass('/notifications', 'Back to the notices');
    view = 'guardian';
    await go('/detail/1');
    expect(wayBack.toNotices()).toBe(true);
    // The frame has the arrow; that of the page would be the same once more.
    expect(main.querySelector<HTMLElement>('#back')!.hidden).toBe(true);
    await click('back');
    expect([router().url, main.scrollTop, wayBack.toNotices()]).toEqual(['/notifications', 120, false]);
  });

  it('has no arrow to the notices after the menu, and keeps it for the way back to the page of a notice', async () => {
    await go('/notifications');
    await go('/list');
    expect(wayBack.toNotices()).toBe(false);
    await go('/notifications');
    await go('/notifications/1');
    wayBack.pass('/notifications', 'Back to the notices');
    await go('/detail/1');
    await go('/list');
    expect(wayBack.toNotices()).toBe(false);
    expect(wayBack.back('/detail/1')).toBe(true);
    await harness.fixture.whenStable();
    expect(wayBack.toNotices()).toBe(true);
  });

  it('has a list to go back to for a notice that was opened by its address', async () => {
    await go('/notifications/1');
    wayBack.pass('/notifications', 'Back to the notices');
    await go('/detail/1');
    expect([wayBack.from(), wayBack.toNotices()]).toEqual(['Back to the notices', true]);
    await go('/list');
    expect(wayBack.toNotices()).toBe(false);
  });

  it('forgets the pages of another view, and everything at the end', async () => {
    await leftList();
    view = 'guardian';
    await go('/detail/1');
    expect(arrow()).toBe('Above');
    await leftList();
    end();
    end = wayBack.begin(
      () => main,
      () => view,
    );
    await go('/detail/2');
    expect(arrow()).toBe('Above');
  });
});
