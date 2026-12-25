import { TestBed } from '@angular/core/testing';
import { ListSchoolDatesResponse, SchoolDate } from '../../../gen/schulkern/core/v1/dates';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { DateForm } from './date-form';
import { DatesApi } from './dates.api';
import { datesDictionary } from './dates.i18n';

// UJ-17.S145, REQ-CUST-COMM-021: the form says who will be told as the server does it.
describe('what the form of a date says about the notices', () => {
  async function render(date: Partial<SchoolDate>, inPreparation: boolean, releaseTells = false) {
    TestBed.configureTestingModule({
      providers: [
        { provide: DatesApi, useValue: {} },
        { provide: SessionStore, useValue: { me: () => ({ today: { year: 2027, month: 1, day: 11 } }) } },
      ],
    });
    await TestBed.inject(I18n).use('de-CH');
    await TestBed.inject(I18n).register('dates', datesDictionary);
    const fixture = TestBed.createComponent(DateForm);
    const day = { year: 2027, month: 9, day: 1 };
    const state = {
      yearId: 'y',
      years: [{ id: 'y', inPreparation }],
      kinds: [{ id: 'k', name: 'Abend' }],
      releaseTells,
    };
    fixture.componentRef.setInput('state', ListSchoolDatesResponse.fromPartial(state));
    const stored = { id: 'd', kindId: 'k', title: 'Abend', firstDay: day, lastDay: day, ...date };
    fixture.componentRef.setInput('date', SchoolDate.fromPartial(stored));
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const there = (id: string) => el.querySelector(`[data-e2e="date.form.${id}"]`) !== null;
    return { tells: there('tells'), draft: there('draft') };
  }

  it('is everyone it is for in a released year, and nobody in one in preparation; it is no draft again in either', async () => {
    expect(await render({}, false)).toEqual({ tells: true, draft: false });
    TestBed.resetTestingModule();
    expect(await render({}, true)).toEqual({ tells: false, draft: false });
  });
});
