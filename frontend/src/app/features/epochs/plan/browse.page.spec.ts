import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { Subject, startWith } from 'rxjs';
import { SearchOfferingsResponse } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { BrowsePage } from './browse.page';
import { PlanApi } from './plan.api';
import { planDictionary } from './plan.i18n';

// UJ-15.S5: the filters live in the address, which follows a moment after the click.
describe('BrowsePage', () => {
  it('keeps the first of two quick choices, also before the address has followed', async () => {
    const asked: Record<string, string | null>[] = [];
    const address = new Subject<ReturnType<typeof convertToParamMap>>();
    const answer = SearchOfferingsResponse.fromPartial({ epoch: { id: 'e3', number: 3 }, plan: {} });
    const api = {
      changes: signal(0),
      child: signal(''),
      children: signal([]),
      behalf: signal(''),
      lastSearch: {},
      lastCard: '',
      search: () => Promise.resolve(answer),
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { queryParamMap: address.pipe(startWith(convertToParamMap({}))) } },
        { provide: PlanApi, useValue: api },
        {
          provide: SessionStore,
          useValue: { me: signal(undefined), view: signal(0), features: signal(['epochs']), chores: signal(false) },
        },
      ],
    });
    await TestBed.inject(I18n).register('plan', planDictionary);
    const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockImplementation((_, extras) => {
      asked.push(extras!.queryParams!);
      return Promise.resolve(true);
    });
    const fixture = TestBed.createComponent(BrowsePage);
    await fixture.whenStable();
    const at = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLInputElement>(`[data-e2e="${id}"]`)!;
    at('browse.chip.free').click();
    at('browse.q').value = 'Chor';
    at('browse.q').dispatchEvent(new Event('input'));
    expect(navigate).toHaveBeenCalledTimes(2);
    expect(asked.at(-1)).toMatchObject({ q: 'Chor', free: '0' });
    // What the address says afterwards holds: the way back shows the filters of that page.
    address.next(convertToParamMap({ places: '1' }));
    await fixture.whenStable();
    at('browse.chip.free').click();
    expect(asked.at(-1)).toMatchObject({ q: null, free: '0', places: '1' });
  });
});
