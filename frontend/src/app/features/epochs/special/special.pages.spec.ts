import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Subject, of } from 'rxjs';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import {
  DayLesson,
  DayLessonKind,
  DayLessonState,
  GetSpecialDayResponse,
  GetSpecialWeekResponse,
  ListSpecialDaysResponse,
  SpecialEnrolmentState,
  SpecialParticipant,
  SpecialWeek,
} from '../../../../gen/schulkern/epochs/v1/special_days';
import { I18n } from '../../../core/i18n/i18n';
import { EventStream } from '../../../core/rpc/events';
import { SessionStore } from '../../../core/rpc/session.store';
import { SpecialDayPage } from './special-day.page';
import { SpecialDaysApi } from './special-days.api';
import { SpecialDaysPage } from './special-days.page';
import { SpecialChoice, SpecialSlot } from './special-slot';
import { SpecialWeekCard } from './special-week';

const t = (k: string, p?: Record<string, string | number>) => (p ? `${k} ${JSON.stringify(p)}` : k);
const i18n = { t, locale: () => 'de-CH', register: () => Promise.resolve() } as unknown as I18n;
const day = (d: number, month = 3) => ({ year: 2027, month, day: d });
const CONFIRMED = SpecialEnrolmentState.SPECIAL_ENROLMENT_STATE_CONFIRMED;

const list = ListSpecialDaysResponse.fromPartial({
  canEdit: true,
  epochs: [{ id: 'e3', number: 3, firstDay: day(1, 2), lastDay: day(9, 4) }],
  classes: [{ id: 'c', name: '5a' }],
  days: [{ id: 'd', audience: ['5a'], children: 9, fields: { name: 'Projektwoche', epochId: 'e3' } }],
});
const page = (released: boolean) =>
  GetSpecialDayResponse.fromPartial({
    canEdit: true,
    canOffer: true,
    canDecide: true,
    teachers: [{ id: 'p', name: 'Petra Lang' }],
    day: {
      id: 'd',
      rowVersion: 1n,
      released,
      audience: ['5a'],
      children: 9,
      fields: {
        epochId: 'e3',
        name: 'Projektwoche',
        firstDay: day(8),
        lastDay: day(12),
        classIds: ['c'],
        times: [{ weekday: 0, startsAt: '08:00', endsAt: '12:00', number: 1 }],
        windowOpens: new Date('2027-02-08T07:00:00Z'),
        windowCloses: new Date('2027-02-19T17:00:00Z'),
      },
    },
    offerings: [
      {
        id: 'o',
        rowVersion: 2n,
        canEdit: true,
        fields: { title: 'Hütte bauen', days: [day(8)], startsAt: '08:00', endsAt: '12:00', maxParticipants: 12 },
      },
    ],
    clashes: [
      {
        offeringId: 'u',
        date: day(8),
        title: 'Werken',
        children: 3,
        startsAt: '08:00',
        endsAt: '09:30',
        teacherNames: ['Petra Lang'],
      },
    ],
  });

describe('the pages of the special days', () => {
  const calls = {
    list: vi.fn(),
    get: vi.fn(),
    weeks: vi.fn(),
    save: vi.fn(),
    release: vi.fn(),
    remove: vi.fn(),
    saveOffering: vi.fn(),
    releaseOffering: vi.fn(),
    removeOffering: vi.fn(),
    participants: vi.fn(),
    enrol: vi.fn(),
    cover: vi.fn(),
  };
  const params = { paramMap: convertToParamMap({ id: 'd' }) };

  beforeEach(() => {
    vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    for (const f of Object.values(calls)) f.mockReset().mockResolvedValue(undefined);
    calls.list.mockResolvedValue(list);
    calls.get.mockResolvedValue(page(true));
    params.paramMap = convertToParamMap({ id: 'd' });
    const api = { changes: signal(0), ...calls };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        SpecialChoice,
        { provide: I18n, useValue: i18n },
        { provide: SessionStore, useValue: { me: signal({ userId: 'p', today: day(1) }) } },
        {
          provide: ActivatedRoute,
          useFactory: () => ({
            paramMap: of(params.paramMap),
            snapshot: { paramMap: params.paramMap, queryParamMap: convertToParamMap({}) },
          }),
        },
      ],
    });
    for (const c of [SpecialDaysPage, SpecialDayPage, SpecialWeekCard])
      TestBed.overrideComponent(c, { set: { providers: [{ provide: SpecialDaysApi, useValue: api }] } });
  });

  async function open(
    component: typeof SpecialDaysPage | typeof SpecialDayPage | typeof SpecialWeekCard,
    epoch = '',
    team = false,
  ) {
    const fixture = TestBed.createComponent<unknown>(component);
    if (epoch) fixture.componentRef.setInput('epochId', epoch);
    if (team) fixture.componentRef.setInput('team', true);
    const el = fixture.nativeElement as HTMLElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const text = (id: string) => all(id).map((x) => x.textContent?.replace(/\s+/g, ' ').trim());
    const click = async (id: string) => {
      all(id)[0].click();
      await fixture.whenStable();
    };
    const fill = async (id: string, value: string) => {
      const field = all(id)[0] as HTMLInputElement;
      field.value = value;
      field.dispatchEvent(new Event(field.tagName === 'SELECT' ? 'change' : 'input'));
      await fixture.whenStable();
    };
    await vi.waitFor(async () => {
      await fixture.whenStable();
      expect(el.textContent).not.toBe('');
    });
    return { el, all, text, click, fill };
  }

  it('lists the special days of the year, and says when they did not load', async () => {
    const p = await open(SpecialDaysPage);
    expect(p.text('specials.day.name')).toEqual(['Projektwoche']);
    expect(p.text('specials.day.dates')[0]).toContain('epochs.name {"n":3}');
    calls.list.mockRejectedValue(new Error('away'));
    expect((await open(SpecialDaysPage)).text('specials.failed')).toHaveLength(1);
  });

  it('releases a draft, whose clashes are decided only later', async () => {
    calls.get.mockResolvedValue(page(false));
    const p = await open(SpecialDayPage);
    expect(p.text('special.clash.title')).toEqual(['Werken']);
    expect(p.all('special.clash.choice')).toHaveLength(0);
    calls.get.mockResolvedValue(page(true));
    await p.click('special.release');
    expect(calls.release).toHaveBeenCalledWith(expect.objectContaining({ id: 'd', rowVersion: 1n }));
    expect(p.text('special.state')).toEqual(['special.released']);
  });

  it('drops a usual offering, names a substitute and takes the decision back', async () => {
    const p = await open(SpecialDayPage);
    for (const [choice, asked] of [
      ['dropped', { dropped: true }],
      ['p', { substituteId: 'p' }],
      ['', {}],
    ] as const) {
      await p.fill('special.clash.choice', choice);
      expect(calls.cover).toHaveBeenLastCalledWith('d', expect.objectContaining({ offeringId: 'u' }), asked);
    }
    // One that was refused does not stay on the screen as if it held.
    calls.cover.mockRejectedValueOnce(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    await p.fill('special.clash.choice', 'dropped');
    expect((p.all('special.clash.choice')[0] as HTMLSelectElement).value).toBe('');
  });

  it('says of a dropped offering that the reason is gone, and offers only to take it back', async () => {
    const clash = { ...page(true).clashes[0]!, dropped: true, reasonGone: true };
    calls.get.mockResolvedValue({ ...page(true), clashes: [clash] });
    const p = await open(SpecialDayPage);
    expect(p.text('special.clash.gone')).toHaveLength(1);
    expect(p.all('special.clash.open')).toHaveLength(0);
    const options = [...(p.all('special.clash.choice')[0] as HTMLSelectElement).options].map((o) => o.text.trim());
    expect(options).toEqual(['special.clash.back', 'special.clash.dropped']);
    await p.fill('special.clash.choice', '');
    expect(calls.cover).toHaveBeenLastCalledWith('d', expect.objectContaining({ offeringId: 'u' }), {});
  });

  it('offers nothing for an offering of a day that is over, and says what was decided', async () => {
    const [clash] = page(true).clashes;
    const past = { ...clash!, dropped: true, date: { year: 2026, month: 1, day: 5 } };
    calls.get.mockResolvedValue({
      ...page(true),
      clashes: [
        past,
        { ...past, dropped: false, substituteId: 'p', substituteName: 'Petra Lang' },
        { ...past, dropped: false },
        { ...past, date: day(1) },
      ],
    });
    const p = await open(SpecialDayPage);
    const choices = p.all('special.clash').map((c) => !!c.querySelector('[data-e2e="special.clash.choice"]'));
    expect(choices).toEqual([false, false, false, true]);
    expect(p.text('special.clash')[0]).toContain('special.clash.dropped');
    expect(p.text('special.clash')[1]).toContain('special.clash.by {"name":"Petra Lang"}');
  });

  it('deletes only after a second click, and says why it was refused', async () => {
    const go = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    calls.remove.mockRejectedValueOnce(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    const p = await open(SpecialDayPage);
    await p.click('special.remove');
    expect(calls.remove).not.toHaveBeenCalled();
    await p.click('special.remove.yes');
    expect(p.text('special.page.said')).toEqual(['special.error.stale']);
    expect(go).not.toHaveBeenCalled();
    await p.click('special.remove');
    await p.click('special.remove.yes');
    expect(go).toHaveBeenCalledWith(['/modules/special']);
  });

  it('saves a new offering with the days and times of the special day, and shows what clashes with it', async () => {
    calls.saveOffering.mockResolvedValue({ busy: [{ room: true, title: 'Chor', date: day(8) }] });
    const p = await open(SpecialDayPage);
    await p.click('special.offer.add');
    await p.click('special.offer.save');
    expect(calls.saveOffering).not.toHaveBeenCalled();
    await p.fill('special.offer.title', 'Tierspuren');
    await p.click('special.offer.save');
    expect(calls.saveOffering).toHaveBeenCalledWith(
      'd',
      undefined,
      expect.objectContaining({ title: 'Tierspuren', startsAt: '08:00', endsAt: '12:00', teacherIds: ['p'] }),
    );
    expect(calls.saveOffering.mock.calls[0][2].days).toHaveLength(5);
    expect(p.text('special.busy')[0]).toContain('special.busy.room {"title":"Chor","day":"Mo, 08.03."}');
  });

  it('shows the children of an offering, and enrols, declines and finds them', async () => {
    calls.participants.mockResolvedValue([
      SpecialParticipant.fromPartial({ studentId: 'a', name: 'Emma', className: '5a', canChange: true }),
      SpecialParticipant.fromPartial({ studentId: 'b', name: 'Leo', className: '5a', canChange: true, state: 1 }),
      SpecialParticipant.fromPartial({ studentId: 'c', name: 'Timo', className: '5a', state: CONFIRMED }),
    ]);
    const p = await open(SpecialDayPage);
    await p.click('special.offer.children');
    expect(p.text('special.child.name')).toEqual(['Emma', 'Leo', 'Timo']);
    expect(p.all('special.child.enrol')).toHaveLength(2);
    expect(p.all('special.child.remove')).toHaveLength(1);
    calls.enrol.mockRejectedValueOnce(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'full'));
    await p.click('special.child.enrol');
    expect(calls.enrol).toHaveBeenCalledWith('o', 'a', true);
    expect(p.text('special.children.said')).toEqual(['special.error.full']);
    await p.click('special.child.remove');
    expect(calls.enrol).toHaveBeenLastCalledWith('o', 'b', false);
    await p.fill('search', 'timo');
    expect(p.text('special.child.name')).toEqual(['Timo']);
  });

  it('is an empty form at /new, and only for who may', async () => {
    params.paramMap = convertToParamMap({ id: 'new' });
    const p = await open(SpecialDayPage);
    expect(calls.get).not.toHaveBeenCalled();
    await p.click('special.form.save');
    expect(p.text('special.form')[0]).toContain('special.error.name');
    calls.list.mockResolvedValue({ ...list, canEdit: false });
    expect((await open(SpecialDayPage)).text('special.page.failed')).toHaveLength(1);
  });

  it('puts the special week in the place of the usual one where it is chosen or holds today', async () => {
    const week = (firstDay: number): SpecialWeek =>
      SpecialWeek.fromPartial({
        id: 'd',
        name: 'Projektwoche',
        firstDay: day(firstDay),
        lastDay: day(12),
        canEnrol: true,
        offerings: [{ id: 'o', fields: { title: 'Hütte bauen', days: [day(8)], startsAt: '08:00', endsAt: '12:00' } }],
      });
    const answer = (...weeks: SpecialWeek[]) => GetSpecialWeekResponse.fromPartial({ weeks });
    calls.weeks.mockResolvedValue(answer(week(8)));
    const p = await open(SpecialWeekCard, 'e3');
    const choice = TestBed.inject(SpecialChoice);
    expect([choice.shown(), choice.today()]).toEqual(['', false]);
    await p.click('special.pick');
    expect(choice.shown()).toBe('d');
    expect(p.all('special.day')).toHaveLength(5);
    expect(p.all('special.slot')).toHaveLength(0);
    const chosen = week(8);
    chosen.offerings[0].state = CONFIRMED;
    chosen.lessons = [lesson('o', 'Hütte bauen', { special: true })];
    calls.weeks.mockResolvedValue(answer(chosen));
    (p.all('special.offering')[0].querySelector('button') as HTMLButtonElement).click();
    await vi.waitFor(() => expect(p.text('special.slot.title')).toEqual(['Hütte bauen']));
    expect(calls.enrol).toHaveBeenCalledWith('o', '', true);
    await p.click('special.usual');
    expect(choice.shown()).toBe('');

    calls.weeks.mockResolvedValue(answer(week(1)));
    await open(SpecialWeekCard, 'e3');
    expect([choice.shown(), choice.today()]).toEqual(['d', true]);
  });

  const lesson = (lessonId: string, title: string, more: Partial<DayLesson> = {}) =>
    DayLesson.fromPartial({
      date: day(8),
      lessonId,
      title,
      startsAt: '08:00',
      endsAt: '09:00',
      state: DayLessonState.DAY_LESSON_STATE_HELD,
      ...more,
    });

  it('shows a teacher everything she has on the days, also what does not take place or somebody else holds', async () => {
    const w = SpecialWeek.fromPartial({
      id: 'd',
      name: 'Projektwoche',
      firstDay: day(1),
      lastDay: day(12),
      lessons: [
        lesson('a', 'Werken'),
        lesson('b', 'Chor', { state: DayLessonState.DAY_LESSON_STATE_AWAY }),
        lesson('c', 'Mathematik', { state: DayLessonState.DAY_LESSON_STATE_COVERED, substituteName: 'Ruth Ammann' }),
        lesson('e', 'Theater', { state: DayLessonState.DAY_LESSON_STATE_DROPPED }),
        lesson('o', 'Hütte bauen', { special: true, startsAt: '13:30', endsAt: '15:30' }),
        lesson('w', 'Teamzeit', { kind: DayLessonKind.DAY_LESSON_KIND_BLOCK, startsAt: '16:00' }),
        lesson('t', 'Emma Vogel', { kind: DayLessonKind.DAY_LESSON_KIND_COACHING, startsAt: '17:00' }),
      ],
    });
    calls.weeks.mockResolvedValue(GetSpecialWeekResponse.fromPartial({ weeks: [w] }));
    const p = await open(SpecialWeekCard, 'e3', true);
    expect(p.text('special.slot.title')).toEqual([
      'Werken',
      'Chor',
      'Mathematik',
      'Theater',
      'Hütte bauen',
      'Teamzeit',
      'special.coaching',
    ]);
    expect(p.text('special.slot.state')).toEqual([
      'special.day.away',
      'special.clash.by {"name":"Ruth Ammann"}',
      'special.clash.dropped',
    ]);
    expect(p.all('special.slot.title').map((a) => a.getAttribute('href'))).toEqual([
      '/modules/offering/a',
      '/modules/offering/b',
      '/modules/offering/c',
      '/modules/offering/e',
      '/modules/special/d',
      null,
      null,
    ]);
    expect(p.all('special.slot').at(-1)?.textContent).toContain('Emma Vogel');
    expect(p.all('special.offerings')).toHaveLength(0);
  });

  it('says above the usual week what a special day of others changes', async () => {
    calls.weeks.mockResolvedValue(
      GetSpecialWeekResponse.fromPartial({
        changes: [
          lesson('a', 'Werken', { state: DayLessonState.DAY_LESSON_STATE_DROPPED }),
          lesson('b', 'Chor', { substituteName: 'Ruth Ammann' }),
        ],
      }),
    );
    const p = await open(SpecialWeekCard, 'e3');
    expect(p.text('special.change.title')).toEqual(['Werken', 'Chor']);
    expect(p.text('special.change.what')).toEqual(['special.clash.dropped', 'special.clash.by {"name":"Ruth Ammann"}']);
    expect(p.text('special.change.when')[0]).toBe('Mo, 08.03. · 08:00–09:00');
    expect(TestBed.inject(SpecialChoice).changes()).toHaveLength(2);
  });

  it('takes no room without special days, and stays visible when they did not load', async () => {
    calls.weeks.mockResolvedValue(GetSpecialWeekResponse.fromPartial({}));
    const fixture = TestBed.createComponent(SpecialWeekCard);
    fixture.componentRef.setInput('epochId', 'e3');
    const host = fixture.nativeElement as HTMLElement;
    await vi.waitFor(async () => {
      await fixture.whenStable();
      expect(host.classList).toContain('sk-sp-empty');
    });
    expect(host.hidden).toBe(false);
    calls.weeks.mockRejectedValue(new Error('away'));
    const p = await open(SpecialWeekCard, 'e3');
    expect(p.text('special.failed')).toHaveLength(1);
    expect(p.el.classList).not.toContain('sk-sp-empty');
  });

  it('loads the special days of a week only while the epoch has one, or when one is released', async () => {
    calls.weeks.mockResolvedValue(GetSpecialWeekResponse.fromPartial({}));
    const events = new Subject<unknown>();
    TestBed.overrideProvider(EventStream, { useValue: { of: () => events, snapshots: new Subject() } });
    const fixture = TestBed.createComponent(SpecialSlot);
    fixture.componentRef.setInput('epochId', 'e3');
    fixture.componentRef.setInput('there', false);
    const card = () => (fixture.nativeElement as HTMLElement).querySelector('sk-special-week');
    await fixture.whenStable();
    expect(card()).toBeNull();
    expect(calls.weeks).not.toHaveBeenCalled();
    events.next({});
    await vi.waitFor(async () => {
      await fixture.whenStable();
      expect(card()).not.toBeNull();
    });
    expect(calls.weeks).toHaveBeenCalledWith('e3', '');
  });
});
