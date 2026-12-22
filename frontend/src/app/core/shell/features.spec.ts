import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { provideNgGoRpc } from 'nggorpc';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { featureCatalog, featureRoutes } from './features';

/** WhoAmI as the server answers it for Mirjam (seed UP-01), with the given features. */
const whoAmI = (features: string[]): WhoAmIResponse => ({
  userId: '0198',
  firstName: 'Mirjam',
  lastName: 'Keller',
  email: 'mirjam@example.ch',
  roles: [Role.ROLE_GUARDIAN],
  features,
  today: { year: 2027, month: 1, day: 11 },
  appearance: undefined,
  locale: 'de-CH',
  env: 'development',
  build: 'dev',
  appearanceVersion: 0n,
  gradeLabels: [],
});

@Component({ template: '<p data-e2e="fixture.page"></p>' })
class FixturePage {}

@Component({ template: '<p data-e2e="fallback.page"></p>' })
class FallbackPage {}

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

  it('knows the epochs feature under /modules, /plan, /coachees, /reports and /surveys, the half-days under /half-days', () => {
    expect(Object.keys(featureCatalog)).toEqual([
      'modules',
      'plan',
      'coachees',
      'half-days',
      'reports',
      'surveys',
      'exports',
    ]);
    expect(featureCatalog['half-days']?.feature).toBe('schedules');
    expect(featureCatalog['plan']?.feature).toBe('epochs');
    expect(featureCatalog['modules']?.feature).toBe('epochs');
    expect(featureRoutes().map((r) => r.path)).toEqual([
      'modules',
      'plan',
      'coachees',
      'half-days',
      'reports',
      'surveys',
      'exports',
    ]);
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
});
