import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { MyChild } from '../../../gen/schulkern/core/v1/family';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { GetScheduleResponse, SchedulePreview } from '../../../gen/schulkern/schedules/v1/schedules';
import { familyDictionary } from '../../core/family/family.i18n';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { SchedulePage } from './schedule.page';
import { SchedulesApi } from './schedules.api';
import { schedulesDictionary } from './schedules.i18n';

// UJ-02.S1, S13: the form starts with the week that holds on the chosen day, says who reads the reason, and a guardian who may not see
// the requests is not told that there is none.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** Six half-days to the 1st of November, then seven (Friday morning is approved). */
const LEO: Parameters<typeof GetScheduleResponse.fromPartial>[0] = {
  studentId: 'leo',
  firstName: 'Leo',
  name: 'Leo Keller',
  current: { from: day(2026, 8, 17), through: day(2026, 11, 1), halfDays: '1111001010' },
  upcoming: [{ from: day(2026, 11, 2), through: day(2027, 7, 2), halfDays: '1111101010' }],
  enrolledThrough: day(2027, 7, 2),
  canRequest: true,
  seesRequests: true,
};

describe('the timetable of a child', () => {
  async function render(
    schedule: Parameters<typeof GetScheduleResponse.fromPartial>[0],
    seesTimetable = true,
    address: Record<string, string> = {},
    askSchool = false,
    held = false,
  ) {
    const changes = signal(0);
    const answer = { schedule, custody: true };
    const asked: string[] = [];
    const sent: string[] = [];
    const previews: { answer: () => void; fail: () => void }[] = [];
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: ActivatedRoute, useValue: { snapshot: { queryParamMap: convertToParamMap(address) } } },
        {
          provide: SessionStore,
          useValue: { view: signal(Role.ROLE_GUARDIAN), me: signal({ today: day(2026, 10, 5) }) },
        },
        {
          provide: SchedulesApi,
          useValue: {
            changes,
            children: () =>
              Promise.resolve([
                MyChild.fromPartial({
                  studentId: 'leo',
                  firstName: 'Leo',
                  seesTimetable: seesTimetable && answer.custody,
                  askSchool,
                  rights: { custody: answer.custody, infoOnly: !answer.custody },
                }),
              ]),
            request: (r: { halfDays: string }) => {
              sent.push(r.halfDays);
              return Promise.resolve();
            },
            schedule: (id: string) => {
              asked.push(id);
              if (!seesTimetable || !answer.custody)
                return Promise.reject(new GrpcError(GrpcStatus.NOT_FOUND, 'student'));
              return Promise.resolve(GetScheduleResponse.fromPartial(answer.schedule));
            },
            preview: () => {
              // The first choice changes nothing yet.
              const p = SchedulePreview.fromPartial({ before: '1111001010', after: '1111001010' });
              if (!held) return Promise.resolve(SchedulePreview.fromPartial({}));
              return new Promise((answer, reject) =>
                previews.push({ answer: () => answer(p), fail: () => reject(new Error('offline')) }),
              );
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('schedules', schedulesDictionary);
    await i18n.register('family', familyDictionary);
    const fixture = TestBed.createComponent(SchedulePage);
    const settle = async () => {
      for (let round = 0; round < 4; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        // The page loads and decides through promises: let them run, and draw after each round.
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    return {
      at,
      asked,
      previews,
      sent,
      settle,
      form: () => el.querySelector('form')?.textContent ?? '',
      week: () =>
        [...el.querySelectorAll('[data-e2e="halfdays.toggle"]')]
          .map((b) => (b.getAttribute('aria-pressed') === 'true' ? '1' : '0'))
          .join(''),
      click: async (id: string) => {
        at(id)!.click();
        await settle();
      },
      flip: async (index: number) => {
        el.querySelector<HTMLElement>(`[data-e2e="halfdays.toggle"][data-index="${index}"]`)!.click();
        await settle();
      },
      from: async (iso: string) => {
        const input = at('schedule.form.from') as HTMLInputElement;
        input.value = iso;
        input.dispatchEvent(new Event('input'));
        await settle();
      },
      withdrawCustody: () => (answer.custody = false),
      reload: async (next: typeof schedule) => {
        answer.schedule = next;
        changes.update((n) => n + 1);
        await settle();
      },
    };
  }

  it('sends only what the preview has shown: the button waits for the newest one, and not for one that does not come', async () => {
    const page = await render(LEO, true, {}, false, true);
    const waits = () => (page.at('schedule.form.send') as HTMLButtonElement).disabled;
    await page.click('schedule.ask');
    expect(waits()).toBe(true);
    page.previews.at(-1)!.answer();
    await page.settle();
    expect(waits()).toBe(false);
    const first = page.previews.length;
    await page.flip(8);
    await page.flip(7);
    expect(waits()).toBe(true);
    page.previews[first]!.answer();
    await page.settle();
    expect(waits(), 'the answer to an older choice').toBe(true);
    page.previews.at(-1)!.fail();
    await page.settle();
    expect(waits()).toBe(false);
    // What the preview of the older choice said (nothing changes) does not hold this one back.
    const reason = page.at('schedule.form.reason') as HTMLTextAreaElement;
    reason.value = 'Training';
    reason.dispatchEvent(new Event('input'));
    await page.click('schedule.form.send');
    expect(page.sent).toEqual(['1111001100']);
  });

  it('starts with the week that holds on the chosen day and keeps what was switched', async () => {
    const page = await render(LEO);
    await page.click('schedule.ask');
    expect((page.at('schedule.form.from') as HTMLInputElement).value).toBe('2026-10-12');
    expect(page.week()).toBe('1111001010');
    await page.from('2026-11-01');
    expect(page.week(), 'the last day of the first week').toBe('1111001010');
    await page.from('2026-11-02');
    expect(page.week()).toBe('1111101010');
    // Wednesday afternoon is added: it stays when the day goes back to the first week, and Friday morning is not in it.
    await page.flip(7);
    await page.from('2026-10-19');
    expect(page.week()).toBe('1111001110');
    // The other parent's change is approved meanwhile: Thursday afternoon goes.
    await page.reload({
      ...LEO,
      current: { from: day(2026, 8, 17), through: day(2026, 10, 18), halfDays: '1111001010' },
      upcoming: [{ from: day(2026, 10, 19), through: day(2027, 7, 2), halfDays: '1111001000' }],
    });
    expect(page.week()).toBe('1111001100');
  });

  it('keeps a switched half-day over a day that is only passed while the date is typed', async () => {
    const page = await render(LEO);
    await page.click('schedule.ask');
    await page.flip(4);
    expect(page.week()).toBe('1111101010');
    // From November on Friday morning is approved already.
    await page.from('2026-11-02');
    expect(page.week()).toBe('1111101010');
    await page.from('2026-10-19');
    expect(page.week(), 'Friday morning is still asked for').toBe('1111101010');
    // Switched back it is no wish any more, whatever the day.
    await page.flip(4);
    expect(page.week()).toBe('1111001010');
    await page.from('2026-11-02');
    expect(page.week()).toBe('1111101010');
  });

  it('says where the reason is typed that every guardian with custody reads it', async () => {
    const page = await render(LEO);
    await page.click('schedule.ask');
    expect(page.form()).toContain('Die Schulleitung und alle Sorgeberechtigten lesen den Grund.');
    expect(page.form()).toContain('alle Sorgeberechtigten sehen das Gesuch');
  });

  it('says that there is no open request only to a guardian who may see the requests', async () => {
    expect((await render(LEO)).at('schedule.noRequest')?.textContent).toBe('Kein offenes Gesuch.');
    TestBed.resetTestingModule();
    const reader = await render({ ...LEO, canRequest: false, seesRequests: false });
    expect(reader.at('schedule.count')?.textContent).toBe('6 Halbtage');
    expect(reader.at('schedule.noRequest')).toBeNull();
  });

  it('asks for no timetable the guardian may not read', async () => {
    const page = await render(LEO, false);
    expect(page.asked).toEqual([]);
    expect(page.at('schedule.noChild')?.textContent).toBe('Du siehst im Moment von keinem Kind den Stundenplan.');
    TestBed.resetTestingModule();
    // An old link names the child: only one message, not also that something failed.
    const linked = await render(LEO, false, { student: 'leo' });
    expect(linked.asked).toEqual(['leo']);
    expect(linked.at('schedule.noChild')).not.toBeNull();
    expect(linked.at('schedule.failed')).toBeNull();
  });

  // UJ-10.S3
  it('closes the open form when the right to the timetable ends, and says that nothing was saved', async () => {
    const page = await render(LEO);
    await page.click('schedule.ask');
    await page.flip(7);
    page.withdrawCustody();
    await page.reload(LEO);
    expect(page.at('schedule.form')).toBeNull();
    expect(page.at('schedule.gone')?.textContent).toContain('Es wurde nichts gespeichert.');
    expect(page.at('schedule.current')).toBeNull();
  });

  // UJ-10.S3; REQ-CUST-SAFE-012
  it('sends a guardian the school tells by phone there, without a reason and without the way back', async () => {
    const page = await render(LEO, false, {}, true);
    expect(page.at('schedule.askSchool')?.textContent).toContain('am Telefon');
    expect(page.at('schedule.askSchool')?.textContent).not.toMatch(/Abholverbot|KESB/);
    expect(page.at('schedule.noChild')).toBeNull();
    TestBed.resetTestingModule();
    expect((await render(LEO)).at('schedule.askSchool')).toBeNull();
  });
});
