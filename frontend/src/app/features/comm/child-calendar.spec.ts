import { CUSTOM_ELEMENTS_SCHEMA, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, Observable, Subject } from 'rxjs';
import {
  CalendarEntry,
  GetChildCalendarRequest,
  GetChildCalendarResponse,
} from '../../../gen/schulkern/comm/v1/calendar';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { CalendarExport } from '../../core/account/calendar-export';
import { I18n } from '../../core/i18n/i18n';
import { EventStream } from '../../core/rpc/events';
import { SessionStore } from '../../core/rpc/session.store';
import { daysOf, fromNumber, month, monday, rangeOf, toNumber } from './calendar-days';
import { ChildCalendarPage } from './child-calendar.page';
import { commDictionary } from './comm.i18n';
import { PostTabs } from './post-tabs';

// The calendar of a child (slice 8A.7): which days a view shows, and what the page does while answers come late or not at all.

const day = (year: number, m: number, d: number) => ({ year, month: m, day: d });
const text = (d: { year: number; month: number; day: number }) => `${d.day}.${d.month}.${d.year}`;

describe('the days of a view', () => {
  it('begins a week on Monday, also over the end of a year and on a Sunday', () => {
    expect(text(monday(day(2026, 10, 11)))).toBe('5.10.2026');
    expect(text(monday(day(2026, 10, 5)))).toBe('5.10.2026');
    expect(text(monday(day(2027, 1, 1)))).toBe('28.12.2026');
  });

  it('shows whole weeks of a month, and never more than the server gives', () => {
    const { from, until } = rangeOf('month', day(2026, 11, 18), 28);
    expect([text(from), text(until)]).toEqual(['26.10.2026', '6.12.2026']);
    for (let away = 0; away < 24; away++) {
      const r = rangeOf('month', month(day(2026, 1, 31), away), 28);
      expect((toNumber(r.until) - toNumber(r.from) + 1) % 7).toBe(0);
      expect(toNumber(r.until) - toNumber(r.from)).toBeLessThan(62);
    }
    expect(text(month(day(2026, 12, 31), 1))).toBe('1.1.2027');
    expect(text(month(day(2026, 1, 31), -1))).toBe('1.12.2025');
  });

  it('puts a holiday on each of its days, and what has no time first', () => {
    const entries = [
      { id: 'a', startsAt: '08:00', firstDay: day(2026, 10, 12), lastDay: day(2026, 10, 12) },
      { id: 'b', startsAt: '', firstDay: day(2026, 10, 11), lastDay: day(2026, 10, 13) },
    ].map((e) => CalendarEntry.fromPartial(e));
    const days = daysOf(day(2026, 10, 12), day(2026, 10, 14), entries);
    expect(days.map((d) => d.entries.map((e) => e.id).join(''))).toEqual(['ba', 'b', '']);
  });
});

/** The server: the requests it got, answered when the test says so. */
class School {
  readonly asked: { request: GetChildCalendarRequest; answer: Subject<GetChildCalendarResponse> }[] = [];

  createTransport() {
    return {
      request: (_: unknown, __: unknown, request: GetChildCalendarRequest): Observable<GetChildCalendarResponse> => {
        const answer = new Subject<GetChildCalendarResponse>();
        this.asked.push({ request, answer });
        return answer;
      },
    };
  }

  say(index: number, title: string, studentId = 'leo', more: Partial<GetChildCalendarResponse> = {}): void {
    const { request, answer } = this.asked[index]!;
    answer.next(
      GetChildCalendarResponse.fromPartial({
        children: [
          { id: 'leo', firstName: 'Leo' },
          { id: 'nora', firstName: 'Nora' },
        ],
        studentId,
        entries: [{ id: title, title, kind: 'chess', firstDay: request.from, lastDay: request.from }],
        live: ['chess.Changed'],
        ...more,
      }),
    );
    answer.complete();
  }
}

const all = (f: ComponentFixture<unknown>, e2e: string) => [
  ...(f.nativeElement as HTMLElement).querySelectorAll<HTMLElement>(`[data-e2e="${e2e}"]`),
];
const words = (f: ComponentFixture<unknown>, e2e: string) =>
  all(f, e2e).map((e) => e.textContent!.replace(/\s+/g, ' ').trim());

const titles = (f: ComponentFixture<unknown>) =>
  all(f, 'calendar.entry').map((e) => e.querySelector('.sk-strong, .sk-list-title')!.textContent!.trim());

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 3; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
  f.detectChanges();
}

describe('ChildCalendarPage', () => {
  const events = { all: new Subject<unknown>(), snapshots: new Subject<void>(), of: () => NEVER };

  async function page(school: School): Promise<ComponentFixture<ChildCalendarPage>> {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: NG_GO_RPC_CLIENT, useValue: school },
        { provide: EventStream, useValue: events },
        {
          provide: SessionStore,
          useValue: { me: signal({ today: day(2026, 10, 7) }), view: signal(Role.ROLE_GUARDIAN) },
        },
      ],
    });
    TestBed.overrideComponent(ChildCalendarPage, {
      remove: { imports: [CalendarExport, PostTabs] },
      add: { schemas: [CUSTOM_ELEMENTS_SCHEMA] },
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('comm', commDictionary);
    const f = TestBed.createComponent(ChildCalendarPage);
    await settle(f);
    all(f, 'calendar.week')[0]!.click();
    await settle(f);
    return f;
  }

  it('shows only the answer for the days it stands on, whatever comes last', async () => {
    const school = new School();
    const f = await page(school);
    const first = school.asked.length - 1;
    expect(text(school.asked[first]!.request.from!)).toBe('5.10.2026');
    all(f, 'calendar.next')[0]!.click();
    await settle(f);
    school.say(first + 1, 'zweite Woche');
    await settle(f);
    school.say(first, 'erste Woche');
    await settle(f);
    expect(titles(f)).toEqual(['zweite Woche']);
    expect(words(f, 'calendar.span')).toEqual(['12.10.–16.10.2026']);
  });

  it('never shows the entries of one child under the name of the other', async () => {
    const school = new School();
    const f = await page(school);
    school.say(school.asked.length - 1, 'Turnen');
    await settle(f);
    expect(words(f, 'calendar.title')).toEqual(['Kalender von Leo']);
    all(f, 'calendar.child')[1]!.click();
    await settle(f);
    expect(words(f, 'calendar.title')).toEqual(['Kalender von Nora']);
    expect(titles(f)).toEqual([]);
    school.say(school.asked.length - 1, 'Chor', 'nora');
    await settle(f);
    expect(titles(f)).toEqual(['Chor']);
  });

  it('follows the live events that matter, many at once with one more call, and offers another try', async () => {
    const school = new School();
    const f = await page(school);
    school.say(school.asked.length - 1, 'Turnen');
    await settle(f);
    const before = school.asked.length;
    events.all.next({ type: 'other.Changed' });
    expect(school.asked.length).toBe(before);
    for (let n = 0; n < 5; n++) events.all.next({ type: 'chess.Changed' });
    expect(school.asked.length).toBe(before + 1);
    school.say(before, 'Turnen');
    await settle(f);
    expect(school.asked.length).toBe(before + 2);
    school.asked.at(-1)!.answer.error(new Error('lost'));
    await settle(f);
    expect(titles(f)).toEqual(['Turnen']);
    all(f, 'calendar.retry')[0]!.click();
    await settle(f);
    school.say(school.asked.length - 1, 'Schwimmen');
    await settle(f);
    expect(titles(f)).toEqual(['Schwimmen']);
    expect(all(f, 'calendar.failed')).toHaveLength(0);
  });

  it('shows no other days than those asked for when the call fails', async () => {
    const school = new School();
    const f = await page(school);
    school.say(school.asked.length - 1, 'Turnen');
    await settle(f);
    all(f, 'calendar.next')[0]!.click();
    await settle(f);
    expect(titles(f)).toEqual(['Turnen']);
    school.asked.at(-1)!.answer.error(new Error('lost'));
    await settle(f);
    expect(titles(f)).toEqual([]);
    expect(all(f, 'calendar.failed')).toHaveLength(1);
  });

  it('clears the page when a child is not hers any more, and goes on with the other', async () => {
    const school = new School();
    const f = await page(school);
    school.say(school.asked.length - 1, 'Turnen');
    await settle(f);
    all(f, 'calendar.child')[1]!.click();
    await settle(f);
    school.say(school.asked.length - 1, 'Chor', 'nora');
    await settle(f);
    events.all.next({ type: 'schulkern.core.v1.ChildrenChanged' });
    await settle(f);
    school.asked.at(-1)!.answer.error(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'));
    await settle(f);
    expect(titles(f)).toEqual([]);
    expect(school.asked.at(-1)!.request.studentId).toBe('');
    school.say(school.asked.length - 1, 'Turnen');
    await settle(f);
    expect(titles(f)).toEqual(['Turnen']);
    expect(all(f, 'calendar.failed')).toHaveLength(0);
  });

  it('says whom to ask about a child the school tells nothing about here', async () => {
    const school = new School();
    const f = await page(school);
    school.say(school.asked.length - 1, '', 'leo', { entries: [], withheld: true });
    await settle(f);
    expect(words(f, 'calendar.withheld')).toEqual(['Auskunft über Leo gibt dir die Schule am Telefon.']);
    expect(all(f, 'calendar.days')).toHaveLength(0);
  });

  it('goes on at the first new day after Weitere Tage laden', async () => {
    const school = new School();
    const f = await page(school);
    all(f, 'calendar.agenda')[0]!.click();
    await settle(f);
    const { from } = school.asked.at(-1)!.request;
    const on = (n: number) => {
      const d = fromNumber(toNumber(from!) + n);
      return {
        id: `${n}`,
        title: `Tag ${n}`,
        place: '',
        kind: 'chess',
        firstDay: d,
        lastDay: d,
        startsAt: '',
        endsAt: '',
      };
    };
    school.say(school.asked.length - 1, '', 'leo', { entries: [on(0), on(3)] });
    await settle(f);
    all(f, 'calendar.more')[0]!.click();
    await settle(f);
    // The days before stay until the answer comes.
    expect(titles(f)).toHaveLength(2);
    school.say(school.asked.length - 1, '', 'leo', { entries: [on(0), on(3), on(30)] });
    await settle(f);
    expect(all(f, 'calendar.date').indexOf(document.activeElement as HTMLElement)).toBe(2);
    expect(all(f, 'calendar.more')).toHaveLength(0);
  });
});
