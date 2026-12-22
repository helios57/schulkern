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
});
