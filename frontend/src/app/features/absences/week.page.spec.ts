import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideNgGoRpc } from 'nggorpc';
import { GetAbsenceWeekResponse } from '../../../gen/schulkern/absences/v1/absences';
import type { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { AbsencesApi } from './absences.api';
import { absencesDictionary } from './absences.i18n';
import { AbsenceWeekPage } from './week.page';

// UJ-09.S101: the week of the absences while its answers come late or in another order.
describe('AbsenceWeekPage', () => {
  it('shows the week that was asked for last, and what a half-day is called', async () => {
    const asked: { day: LocalDate | undefined; answer: (w: GetAbsenceWeekResponse) => void }[] = [];
    const api = {
      changes: signal(0),
      week: (day: LocalDate | undefined) =>
        new Promise<GetAbsenceWeekResponse>((answer) => asked.push({ day, answer })),
    };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), provideNgGoRpc(), SessionStore, { provide: AbsencesApi, useValue: api }],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('absences', absencesDictionary);
    const fixture = TestBed.createComponent(AbsenceWeekPage);
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let i = 0; i < 6; i++) await fixture.whenStable();
    };
    const week = (monday: number, name: string) =>
      GetAbsenceWeekResponse.fromPartial({
        monday: { year: 2027, month: 1, day: monday },
        days: [
          {
            day: { year: 2027, month: 1, day: monday },
            absent: [{ studentId: name, name, className: '3./4. Klasse', morning: true }],
          },
          { day: { year: 2027, month: 1, day: monday + 1 }, noSchool: true },
        ],
      });
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="absences.week.${id}"]`);
    await settle();
    asked[0]!.answer(week(11, 'Leo Keller'));
    await settle();
    expect(at('absent')?.textContent.replace(/\s+/g, ' ').trim()).toBe('Leo Keller 3./4. Klasse, Vormittag');
    expect(at('noSchool')).not.toBeNull();
    at('after')!.click();
    await settle();
    at('now')!.click();
    await settle();
    expect(asked.slice(1).map((a) => a.day?.day)).toEqual([18, undefined]);
    asked[2]!.answer(week(11, 'Mael Wyss'));
    await settle();
    asked[1]!.answer(week(18, 'Tim Aebi'));
    await settle();
    expect(at('absent')?.textContent).toContain('Mael Wyss');
  });
});
