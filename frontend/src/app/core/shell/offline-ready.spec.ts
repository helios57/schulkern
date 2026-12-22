import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Route, Routes } from '@angular/router';
import { SessionStore } from '../rpc/session.store';
import { OFFLINE_READY, OfflineReady } from './offline-ready';

describe('OfflineReady', () => {
  const setUp = () => {
    const loaded: string[] = [];
    const connected = signal(true);
    const view = signal(1);
    const load = (name: string) => () => Promise.resolve(void loaded.push(name)) as Promise<never>;
    const page = (path: string, more: Route = {}): Route => ({
      path,
      data: OFFLINE_READY,
      loadComponent: load(path),
      ...more,
    });
    TestBed.configureTestingModule({
      providers: [OfflineReady, { provide: SessionStore, useValue: { connected, view, features: () => ['meals'] } }],
    });
    return { loaded, connected, view, page, load, ready: TestBed.inject(OfflineReady) };
  };

  it('loads the marked pages ahead with their texts and sheets, and only those the view may open', async () => {
    const { loaded, page, load, ready } = setUp();
    const routes: Routes = [
      { path: 'plain', loadComponent: load('plain') },
      page('hers', { canMatch: [() => Promise.resolve(false)] }),
      {
        path: 'kitchen',
        data: OFFLINE_READY,
        canMatch: [() => true],
        loadChildren: () =>
          Promise.resolve([
            {
              path: '',
              data: OFFLINE_READY,
              resolve: { texts: load('texts') },
              children: [page('list'), { path: 'menu', loadComponent: load('menu') }],
            },
          ]),
      },
    ];
    await ready.load(routes);
    expect(loaded).toEqual(['texts', 'list']);
    await ready.load(routes);
    expect(loaded).toEqual(['texts', 'list']);
  });

  it('loads nothing without a connection, tries again after a failure, and again for another view', async () => {
    const { loaded, connected, view, page, load, ready } = setUp();
    let broken = true;
    const routes = [
      page('list', { loadComponent: () => (broken ? Promise.reject(new Error('gone')) : load('list')()) }),
    ];
    connected.set(false);
    await ready.load([page('other')]);
    connected.set(true);
    await ready.load(routes);
    expect(loaded).toEqual([]);
    broken = false;
    await ready.load(routes);
    expect(loaded).toEqual(['list']);
    view.set(2);
    await ready.load(routes);
    expect(loaded).toEqual(['list', 'list']);
  });

  it('switches nobody to another view, and spares a device that saves data', async () => {
    const { loaded, view, page, ready } = setUp();
    const teachers = Object.assign(() => Promise.reject(new Error('it would switch her')), {
      fits: (role: number) => role === 2,
    });
    const routes = [page('cards', { canMatch: [teachers] })];
    await ready.load(routes);
    expect(loaded).toEqual([]);
    view.set(2);
    Object.defineProperty(navigator, 'connection', { configurable: true, value: { saveData: true } });
    await ready.load(routes);
    expect(loaded).toEqual([]);
    Object.defineProperty(navigator, 'connection', { configurable: true, value: { saveData: false } });
    await ready.load(routes);
    expect(loaded).toEqual(['cards']);
    delete (navigator as { connection?: unknown }).connection;
  });

  it('loads the page an address has in another view, and fails when a part of it does not come', async () => {
    const { loaded, load, ready } = setUp();
    const of = (role: number) =>
      Object.assign(() => Promise.reject(new Error('it would switch her')), { fits: (r: number) => r === role });
    const page = (name: string, more: Route = {}): Route => ({ path: '', loadComponent: load(name), ...more });
    const pages: Routes = [
      { path: '', pathMatch: 'full', canMatch: [of(3)], redirectTo: 'overview' },
      page('start', { pathMatch: 'full' }),
      { path: 'overview', loadComponent: load('overview') },
      {
        path: 'meals',
        resolve: { texts: load('texts') },
        loadChildren: () =>
          Promise.resolve([
            page('family', { canMatch: [of(1)] }),
            page('office', { canMatch: [of(2)] }),
            { path: ':id', loadComponent: load('student') },
            { path: '**', redirectTo: '/' },
          ]),
      },
      { path: 'gone', loadComponent: () => Promise.reject(new Error('gone')) },
      { path: '**', redirectTo: '' },
    ];
    const at = async (address: string, view: number) => {
      loaded.length = 0;
      await ready.loadPage(pages, address, view);
      return [...loaded];
    };
    expect(await at('/meals', 1)).toEqual(['texts', 'family']);
    expect(await at('/meals', 2)).toEqual(['texts', 'office']);
    expect(await at('/meals/leo', 2)).toEqual(['texts', 'student']);
    // No page there in this view: the start page follows, or what stands for it.
    expect(await at('/meals', 4)).toEqual(['texts', 'start']);
    expect(await at('/nothing', 3)).toEqual(['overview']);
    await expect(ready.loadPage(pages, '/gone', 1)).rejects.toThrow('gone');
  });
});
