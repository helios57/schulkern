import { Component, inject, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NavigationEnd, Router, RouterLink, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { Icon } from '../ui/icon';
import { WayBack } from './way-back';

@Component({ selector: 'sk-test-list', template: '{{ filter() }}' })
class List {
  readonly filter = signal('all');
  constructor() {
    inject(WayBack).keep('list.filter', this.filter);
  }
}

@Component({
  selector: 'sk-test-detail',
  imports: [Icon, RouterLink],
  template: `<a routerLink="/list" [queryParams]="{ epoch: 3 }" id="back"><sk-icon name="back" />List</a>
    <a routerLink="/list" id="link"><sk-icon name="people" />List</a>`,
})
class Detail {}

// REQ-TECH-RPC-008 (UJ-02.S110, E105, issue #432)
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

  it('goes back to the page she came from as she left it: address, choices and place', async () => {
    await leftList();
    await go('/detail/1');
    expect(main.scrollTop).toBe(0);
    await click('back');
    expect(router().url).toBe('/list?epoch=2');
    expect(list().filter()).toBe('wood');
    expect(main.scrollTop).toBe(640);
  });

  it('finds the page again after she went on from the detail and returned', async () => {
    await leftList();
    await go('/detail/1');
    await go('/detail/1/edit');
    await go('/detail/1');
    await click('back');
    expect(router().url).toBe('/list?epoch=2');
    expect(main.scrollTop).toBe(640);
  });

  it('opens the page as the link says when she came from another one, or opened the detail directly', async () => {
    await go('/detail/1');
    await click('back');
    expect(router().url).toBe('/list?epoch=3');
    await leftList();
    await go('/other');
    await go('/detail/1');
    await click('back');
    expect(router().url).toBe('/list?epoch=3');
    expect(list().filter()).toBe('all');
    expect(main.scrollTop).toBe(0);
  });

  it('leaves every other link alone', async () => {
    await leftList();
    await go('/detail/1');
    await click('link');
    expect(router().url).toBe('/list');
    expect(list().filter()).toBe('all');
    expect(main.scrollTop).toBe(0);
  });

  it('forgets the pages of another view, and everything at the end', async () => {
    await leftList();
    view = 'guardian';
    await go('/detail/1');
    await click('back');
    expect(router().url).toBe('/list?epoch=3');
    await leftList();
    end();
    end = wayBack.begin(
      () => main,
      () => view,
    );
    await go('/detail/2');
    await click('back');
    expect(router().url).toBe('/list?epoch=3');
  });
});
