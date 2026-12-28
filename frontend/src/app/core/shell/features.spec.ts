import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Route, Router, Routes, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { provideNgGoRpc } from 'nggorpc';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { featureCatalog, featureRoutes, mealExportOn, startRoutes, withEnd } from './features';
import { shellRoutes } from './shell.routes';

/** WhoAmI as the server answers it for Mirjam (seed UP-01), with the given features. */
const whoAmI = (features: string[], role = Role.ROLE_GUARDIAN): WhoAmIResponse => ({
  userId: '0198',
  firstName: 'Mirjam',
  lastName: 'Keller',
  email: 'mirjam@example.ch',
  roles: [role],
  features,
  today: { year: 2027, month: 1, day: 11 },
  appearance: undefined,
  locale: 'de-CH',
  env: 'development',
  build: 'dev',
  appearanceVersion: 0n,
  device: '',
  gradeLabels: [],
  yearReports: false,
  weekPlans: false,
  chores: false,
  studyTimeName: '',
  roleNames: [],
});

@Component({ template: '<p data-e2e="fixture.page"></p>' })
class FixturePage {}

@Component({ template: '<p data-e2e="fallback.page"></p>' })
class FallbackPage {}

/** Routes with their paths and guards, but an empty page for every page: nothing is asked of a server. */
const bare = (routes: Routes): Routes =>
  routes.map(({ path, pathMatch, canMatch, canActivate, redirectTo, loadComponent, children, loadChildren }) => ({
    path,
    pathMatch,
    canMatch,
    canActivate,
    ...(redirectTo === undefined ? {} : { redirectTo }),
    ...(loadComponent ? { component: FixturePage } : {}),
    ...(children ? { children: bare(children) } : {}),
    ...(loadChildren ? { loadChildren: async () => bare((await loadChildren()) as Routes) } : {}),
  }));

describe('feature routes', () => {
  /** A router with the fixture feature in the catalog; WhoAmI (start) answers with `enabled`. */
  async function setUp(enabled: string[]) {
    let loads = 0;
    let asked = 0;
    TestBed.configureTestingModule({
      providers: [
        provideNgGoRpc(),
        SessionStore,
        provideRouter([
          ...featureRoutes({
            fixture: {
              feature: 'fixture',
              loadChildren: () => {
                loads++;
                return Promise.resolve([{ path: '', component: FixturePage }]);
              },
            },
            // Pages of the staff only.
            staff: {
              feature: 'fixture',
              loadChildren: () => Promise.resolve([{ path: '', component: FixturePage, canMatch: [() => false] }]),
            },
          }),
          { path: '**', component: FallbackPage },
        ]),
      ],
    });
    const store = TestBed.inject(SessionStore);
    store.start = () => {
      asked++;
      store.me.set(whoAmI(enabled));
      return Promise.resolve(true);
    };
    const harness = await RouterTestingHarness.create();
    return { harness, store, loads: () => loads, asked: () => asked };
  }

  it('knows the epochs feature under /modules, /plan, /coachees, /reports and /surveys, the half-days under /half-days, the communication under /post, the lunch under /meals, /kitchen and /lunch, the year reports under /year-reports and /documents, the health data under /health, the logins under /logins, the week plans under /week-plans, who is there under /attendance', () => {
    expect(Object.keys(featureCatalog)).toEqual([
      'modules',
      'plan',
      'coachees',
      'half-days',
      'year-reports',
      'reports',
      'surveys',
      'health',
      'logins',
      'week-plans',
      'exports',
      'post',
      'documents',
      'meals',
      'mealExports',
      'kitchen',
      'lunch',
      'absences',
      'attendance',
      'missing',
      'bus',
    ]);
    expect(featureCatalog['half-days']?.feature).toBe('schedules');
    expect(featureCatalog['year-reports']?.feature).toBe('learning');
    expect(featureCatalog['plan']?.feature).toBe('epochs');
    expect(featureCatalog['post']?.feature).toBe('comm');
    expect(featureCatalog['meals']?.feature).toBe('meals');
    expect(featureCatalog['kitchen']?.feature).toBe('meals');
    expect(featureCatalog['modules']?.feature).toBe('epochs');
    expect(featureRoutes().map((r) => r.path)).toEqual([
      'modules',
      'plan',
      'coachees',
      'half-days',
      'year-reports',
      'reports',
      'surveys',
      'health',
      'logins',
      'week-plans',
      'exports',
      'post',
      'documents',
      'meals',
      'exports',
      'kitchen',
      'lunch',
      'absences',
      'attendance',
      'missing',
      'bus',
    ]);
  });

  it('exports the lunch lines while no feature invoices them (slice 3A.6)', () => {
    expect(mealExportOn(['epochs', 'meals'])).toBe(true);
    expect(mealExportOn(['meals', 'finance'])).toBe(false);
    expect(mealExportOn(['epochs'])).toBe(false);
  });

  it('starts the kitchen on its list and leaves everyone else on the start page, each asked once', async () => {
    for (const [role, url, page] of [
      [Role.ROLE_KITCHEN_STAFF, '/kitchen', 'fixture.page'],
      [Role.ROLE_GUARDIAN, '/', 'fallback.page'],
    ] as const) {
      TestBed.resetTestingModule();
      let matched = 0;
      TestBed.configureTestingModule({
        providers: [
          provideNgGoRpc(),
          SessionStore,
          provideRouter([
            {
              path: '',
              canMatch: [() => ++matched > 0],
              children: [
                ...startRoutes(),
                { path: '', component: FallbackPage, pathMatch: 'full' },
                {
                  path: 'kitchen',
                  children: withEnd([
                    { path: '', component: FixturePage, canMatch: [() => role === Role.ROLE_KITCHEN_STAFF] },
                  ]),
                },
              ],
            },
          ]),
        ],
      });
      TestBed.inject(SessionStore).me.set(whoAmI(['meals'], role));
      const harness = await RouterTestingHarness.create();
      await harness.navigateByUrl('/');
      expect(TestBed.inject(Router).url).toBe(url);
      expect(harness.routeNativeElement?.querySelector(`[data-e2e="${page}"]`)).not.toBeNull();
      // Once for the address, and once more where it leads: the guard of the signed-in area asks the server each time.
      expect(matched).toBe(url === '/' ? 1 : 2);
    }
  });

  it('loads an enabled feature lazily, asking WhoAmI first on a deep link', async () => {
    const { harness, store, loads, asked } = await setUp(['fixture']);
    expect(loads()).toBe(0);
    await harness.navigateByUrl('/fixture');
    expect(harness.routeNativeElement?.querySelector('[data-e2e="fixture.page"]')).not.toBeNull();
    expect(loads()).toBe(1);
    expect(asked()).toBe(1);
    expect(store.features()).toEqual(['fixture']);
    // With an answer at hand the guard does not ask again.
    await harness.navigateByUrl('/');
    await harness.navigateByUrl('/fixture');
    expect(asked()).toBe(1);
  });

  it('never matches, and never downloads, a feature WhoAmI does not list', async () => {
    const { harness, loads } = await setUp([]);
    await harness.navigateByUrl('/fixture');
    expect(harness.routeNativeElement?.querySelector('[data-e2e="fallback.page"]')).not.toBeNull();
    expect(TestBed.inject(Router).url).toBe('/fixture');
    expect(loads()).toBe(0);
  });

  it('ends on the start page, never on an empty one, at an address of a feature that has no page for the view', async () => {
    const { harness } = await setUp(['fixture']);
    for (const url of ['/staff', '/staff/offerings', '/fixture/nowhere']) {
      await harness.navigateByUrl(url);
      expect(harness.routeNativeElement?.querySelector('[data-e2e="fallback.page"]')).not.toBeNull();
      expect(TestBed.inject(Router).url).toBe('/');
    }
  });

  const roles = Object.values(Role).filter((r): r is Role => typeof r === 'number' && r > 0);

  /** The areas of the core that load their routes, beside those of the features. */
  const coreAreas = shellRoutes[0]!.children!.filter((r) => r.path && r.loadChildren && !(r.path in featureCatalog));

  it.each([...coreAreas.map((r) => r.path!), ...Object.keys(featureCatalog)])(
    'shows no view an empty page under /%s',
    async (area) => {
      const load = async (r: Route) => bare((await (r.loadChildren as () => Promise<Routes>)()) as Routes);
      const areas = [...coreAreas, ...featureRoutes()].map((r) => ({
        path: r.path,
        canMatch: r.canMatch,
        loadChildren: () => load(r),
      }));
      const features = [...new Set(Object.values(featureCatalog).map((entry) => entry.feature))];
      for (const role of roles) {
        TestBed.resetTestingModule();
        TestBed.configureTestingModule({
          providers: [
            provideNgGoRpc(),
            SessionStore,
            provideRouter([...areas, { path: '**', component: FallbackPage }]),
          ],
        });
        TestBed.inject(SessionStore).me.set(whoAmI(features, role));
        const harness = await RouterTestingHarness.create();
        for (const url of [`/${area}`, `/${area}/no/such/page`]) {
          await harness.navigateByUrl(url);
          const shown = harness.routeNativeElement?.ownerDocument.querySelector(
            '[data-e2e="fixture.page"], [data-e2e="fallback.page"]',
          );
          expect(shown, `${url} for ${Role[role]}`).toBeTruthy();
        }
      }
    },
  );

  it('has no page an address before it takes: a route without a path that has children is the last of its level', async () => {
    const check = (routes: Routes, area: string): void =>
      routes.forEach((r, i) => {
        if (r.children && r.path === '') expect(routes.length - 1, `the routes of /${area}`).toBe(i);
        if (r.children) check(r.children, area);
      });
    for (const [area, entry] of Object.entries(featureCatalog)) check(await entry.loadChildren(), area);
    expect(withEnd([{ path: '', children: [] }])).toEqual([
      { path: '', children: [{ path: '**', redirectTo: '/' }] },
      { path: '**', redirectTo: '/' },
    ]);
  });

  it('shows two views another page at the same address: the exports of the office and those of finance', async () => {
    for (const [role, page] of [
      [Role.ROLE_SECRETARY, 'exports.page'],
      [Role.ROLE_FINANCE_ADMIN, 'meals'],
    ] as const) {
      TestBed.resetTestingModule();
      const named = (name: string) => async () => [{ path: '', component: name === page ? FixturePage : FallbackPage }];
      TestBed.configureTestingModule({
        providers: [
          provideNgGoRpc(),
          SessionStore,
          provideRouter(
            featureRoutes({
              exports: { ...featureCatalog['exports']!, loadChildren: named('exports.page') },
              mealExports: { ...featureCatalog['mealExports']!, loadChildren: named('meals') },
            }),
          ),
        ],
      });
      TestBed.inject(SessionStore).me.set(whoAmI(['epochs', 'meals'], role));
      const harness = await RouterTestingHarness.create();
      await harness.navigateByUrl('/exports');
      expect(harness.routeNativeElement?.querySelector('[data-e2e="fixture.page"]'), Role[role]).not.toBeNull();
    }
  });
});
