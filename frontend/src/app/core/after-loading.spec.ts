import { TestBed } from '@angular/core/testing';
import { ActivatedRouteSnapshot, Route, RouterStateSnapshot, provideRouter } from '@angular/router';
import { afterLoading } from './after-loading';
import { SessionEnd } from './session-end';

describe('afterLoading', () => {
  const state = (...routes: Route[]) => {
    const child = (rest: Route[]): unknown[] =>
      rest.length ? [{ routeConfig: rest[0], children: child(rest.slice(1)) }] : [];
    return {
      root: { routeConfig: null, children: child(routes) } as unknown as ActivatedRouteSnapshot,
    } as RouterStateSnapshot;
  };
  const setUp = () => {
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    const log: string[] = [];
    const load = (name: string) => () => Promise.resolve(void log.push(name)) as Promise<never>;
    const leave = (to: RouterStateSnapshot) =>
      TestBed.runInInjectionContext(() =>
        afterLoading(() => {
          log.push('asked');
          return false;
        })(null, {} as ActivatedRouteSnapshot, state({ path: 'shell', resolve: { me: load('me') } }), to),
      ) as Promise<boolean>;
    return { log, load, leave };
  };

  it('asks about what is typed only when the next page is there, and never when it cannot be loaded', async () => {
    const { log, load, leave } = setUp();
    const shell: Route = { path: 'other', resolve: { texts: load('texts') } };
    await expect(leave(state(shell, { path: 'plan', loadComponent: load('page') }))).resolves.toBe(false);
    expect(log).toEqual(['texts', 'page', 'asked']);
    log.length = 0;
    const gone = () => Promise.reject(new Error('gone'));
    await expect(leave(state({ path: 'plan', loadComponent: gone }))).rejects.toThrow('gone');
    expect(log).toEqual([]);
  });

  it('holds nobody whose session has ended for a page that is not there', async () => {
    const { log, leave } = setUp();
    TestBed.inject(SessionEnd).end();
    await leave(state({ path: 'login', loadComponent: () => Promise.reject(new Error('gone')) }));
    expect(log).toEqual(['asked']);
  });
});
