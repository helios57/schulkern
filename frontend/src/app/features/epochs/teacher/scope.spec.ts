import { TestBed } from '@angular/core/testing';
import { SetCatalogScopeResponse } from '../../../../gen/schulkern/epochs/v1/catalog';
import { CatalogScope } from '../../../../gen/schulkern/epochs/v1/modules';
import { SchoolSettings } from '../../../../gen/schulkern/core/v1/settings';
import { I18n } from '../../../core/i18n/i18n';
import { EpochsApi } from '../epochs.api';
import { epochsDictionary } from '../epochs.i18n';
import { ModulesApi } from './modules.api';
import { CatalogScopeBar } from './scope';

// REQ-CUST-ACAD-049, UJ-16.S43, S44: the choice of level and site above the module list and the offerings of an epoch.
describe('the level and site choice (slice 2E.8)', () => {
  const levels = [
    { id: 'l1', name: 'Mittelstufe', gradeFrom: 5, gradeTo: 8 },
    { id: 'l2', name: 'Oberstufe', gradeFrom: 9, gradeTo: 12 },
  ];
  const sites = [
    { id: 's1', name: 'Hauptgebäude', inUse: true },
    { id: 's2', name: 'Pavillon', inUse: true },
  ];

  async function render(
    scope: CatalogScope | undefined,
    school: { levels: typeof levels; sites: typeof sites },
    save?: () => Promise<unknown>,
  ) {
    const saved: CatalogScope[] = [];
    const calls: string[][] = [];
    TestBed.configureTestingModule({
      providers: [
        {
          provide: ModulesApi,
          useValue: { schoolSettings: () => Promise.resolve(SchoolSettings.fromPartial(school)) },
        },
        {
          provide: EpochsApi,
          useValue: {
            setCatalogScope: (_key: string, level: string, site: string) => {
              calls.push([level, site]);
              return (
                save?.() ??
                Promise.resolve(
                  SetCatalogScopeResponse.fromPartial({ scope: { levelId: level, siteId: site, chosen: true } }),
                )
              );
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(CatalogScopeBar);
    fixture.componentRef.setInput('scope', scope);
    fixture.componentInstance.saved.subscribe((s) => saved.push(s));
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLSelectElement>(`[data-e2e="${id}"]`);
    return { at, saved, calls, fixture };
  }

  it('draws nothing without a scope (the secretary)', async () => {
    const { at } = await render(undefined, { levels, sites });
    expect(at('scope')).toBeNull();
  });

  it('draws a choice only for a dimension with two values or more', async () => {
    const scope = CatalogScope.fromPartial({});
    const one = await render(scope, { levels, sites: sites.slice(0, 1) });
    expect(one.at('scope.level')).not.toBeNull();
    expect(one.at('scope.site')).toBeNull();
  });

  it('shows the scope in force, the hint when it follows from her class, and saves a pick', async () => {
    const { at, saved, calls, fixture } = await render(CatalogScope.fromPartial({ levelId: 'l1', siteId: 's2' }), {
      levels,
      sites,
    });
    expect(at('scope.level')!.value).toBe('l1');
    expect(at('scope.site')!.value).toBe('s2');
    expect(at('scope.byClass')).not.toBeNull();
    const level = at('scope.level')!;
    level.value = 'l2';
    level.dispatchEvent(new Event('change'));
    await fixture.whenStable();
    expect(calls).toEqual([['l2', 's2']]);
    expect(saved).toEqual([expect.objectContaining({ levelId: 'l2', siteId: 's2', chosen: true })]);
    // The site pick keeps the level in force.
    const site = at('scope.site')!;
    site.value = '';
    site.dispatchEvent(new Event('change'));
    await fixture.whenStable();
    expect(calls[1]).toEqual(['l1', '']);
  });

  it('keeps the hint away once she has chosen', async () => {
    const chosen = await render(CatalogScope.fromPartial({ levelId: 'l1', chosen: true }), { levels, sites });
    expect(chosen.at('scope.byClass')).toBeNull();
  });

  it('tells a failed save and keeps what the page shows', async () => {
    const failing = await render(CatalogScope.fromPartial({ chosen: true }), { levels, sites }, () =>
      Promise.reject(new Error('no')),
    );
    const level = failing.at('scope.level')!;
    level.value = 'l1';
    level.dispatchEvent(new Event('change'));
    await failing.fixture.whenStable();
    expect(failing.at('scope.failed')).not.toBeNull();
    expect(failing.saved).toEqual([]);
  });
});
