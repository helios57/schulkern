import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { describe, expect, it } from 'vitest';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { TeacherYear } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';
import { reportsDictionary } from './reports.i18n';
import { ReportsApi } from './reports.api';
import { TeacherYearPage } from './teacher-year.page';

// The students of a teacher's year (UJ-16.S27): the teacher and the epoch chosen, the list and the CSV are always the same.
describe('the students of a teacher', () => {
  it('goes back to the teacher and the epoch on the screen when the list did not load', async () => {
    let fails = false;
    const asked: string[] = [];
    const teachers = [
      { userId: 'ruth', name: 'Ruth Ammann' },
      { userId: 'lukas', name: 'Lukas Meier' },
    ];
    const api = {
      changes: signal(0),
      teacherYear: (teacher: string, epoch: string) => {
        asked.push(`${teacher}/${epoch}`);
        if (fails) return Promise.reject(new Error('offline'));
        return Promise.resolve(
          TeacherYear.fromPartial({
            epochs: [
              { id: 'e1', number: 1 },
              { id: 'e2', number: 2 },
            ],
            teacher: teachers.find((t) => t.userId === (teacher || 'ruth')),
            teachers,
          }),
        );
      },
    };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: SessionStore, useValue: { view: signal(Role.ROLE_SCHOOL_ADMIN) } }],
    });
    TestBed.overrideComponent(TeacherYearPage, { set: { providers: [{ provide: ReportsApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('reports', reportsDictionary);
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(TeacherYearPage);
    const root = fixture.nativeElement as HTMLElement;
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
      }
    };
    const select = (id: string) => root.querySelector<HTMLSelectElement>(`[data-e2e="${id}"]`)!;
    const pick = async (id: string, value: string) => {
      select(id).value = value;
      select(id).dispatchEvent(new Event('change'));
      await settle();
    };
    await settle();
    await pick('ty.epoch', 'e1');
    fails = true;
    await pick('ty.teacher', 'lukas');
    expect(root.querySelector('[data-e2e="ty.failed"]')).not.toBeNull();
    expect([select('ty.teacher').value, select('ty.epoch').value]).toEqual(['ruth', 'e1']);
    await pick('ty.epoch', 'e2');
    expect([select('ty.teacher').value, select('ty.epoch').value]).toEqual(['ruth', 'e1']);
    expect(root.querySelector('[data-e2e="ty.title"]')!.textContent).toContain('Ruth Ammann');
    // The next choice starts from the list on the screen, not from the one that failed.
    fails = false;
    await pick('ty.epoch', '');
    expect(asked).toEqual(['/', '/e1', 'lukas/e1', '/e2', '/']);
  });
});
