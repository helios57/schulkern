import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { CoachingAppointment, CoachingRepeat, CoachingWarning } from '../../../../gen/schulkern/epochs/v1/coaching';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { planDictionary } from '../plan/plan.i18n';
import { CoachingAppointmentsApi } from './coaching.api';
import { CoachingForm } from './coaching-form';
import { CoachingSection } from './coaching-section';

// Slice 2F.9e: a day the server refuses (UJ-16.S58, E48) stands next to its field, in the form and in *Entfernen ab*.

/** The coaching windows beside the grid's. */
let OWN: { weekday: number; startsAt: string; endsAt: string }[] = [];

const ONCE: CoachingAppointment = {
  id: 'a1',
  coachUserId: 'c1',
  coachName: 'Lukas Meier',
  gridId: 'g1',
  weekday: 5,
  windowId: '',
  startsAt: '14:00',
  endsAt: '14:30',
  repeat: CoachingRepeat.COACHING_REPEAT_ONCE,
  firstDay: { year: 2026, month: 11, day: 13 },
  lastDay: { year: 2026, month: 11, day: 13 },
  note: '',
  overrideReason: '',
  studentIds: ['s1'],
  studentNames: ['Nora Keller'],
  rowVersion: 1n,
  overlap: false,
  overlapOfferingIds: [],
  inHolidays: false,
  startsInEpoch: false,
  endsInEpoch: false,
  colour: 0,
  exceptions: [],
  elsewhere: [],
};
const FROM = 'Das Datum darf nicht vor dem Montag dieser Woche und nicht nach dem letzten Termin liegen.';
const FIRST = 'Der Termin muss auf den gewählten Wochentag fallen und darf nicht vor dem Tag unter «Ab» liegen.';

const refuse = (message: string, code = GrpcStatus.INVALID_ARGUMENT) => Promise.reject(new GrpcError(code, message));

interface Drawn {
  detectChanges(): void;
  whenStable(): Promise<unknown>;
  nativeElement: HTMLElement;
}

async function settle(fixture: Drawn) {
  for (let round = 0; round < 4; round++) {
    fixture.detectChanges();
    await fixture.whenStable();
  }
  fixture.detectChanges();
}

async function setup(api: object) {
  TestBed.configureTestingModule({
    providers: [
      { provide: SessionStore, useValue: { me: signal({ today: { year: 2026, month: 11, day: 2 } }) } },
      {
        provide: CoachingAppointmentsApi,
        useValue: {
          windows: () => Promise.resolve([]),
          list: () => Promise.resolve({ markedWindowIds: [], ownWindows: OWN }),
          ...api,
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('plan', planDictionary);
}

const at = (f: Drawn, id: string) => f.nativeElement.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
const press = async (f: Drawn, id: string) => {
  at(f, id)!.click();
  await settle(f);
};
const type = async (f: Drawn, id: string, value: string) => {
  const field = at(f, id) as HTMLInputElement;
  field.value = value;
  field.dispatchEvent(new Event('input'));
  await settle(f);
};
/** The error of the field that holds the input. */
const errorOf = (f: Drawn, id: string) =>
  at(f, id)!.closest('.sk-field')!.querySelector('[data-e2e="coaching.form.error"]')?.textContent.trim();

describe('a refused day of a coaching appointment (slice 2F.9e)', () => {
  beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));
  afterEach(() => vi.restoreAllMocks());

  async function openForm(appointment: CoachingAppointment) {
    const f = TestBed.createComponent(CoachingForm);
    f.componentRef.setInput('studentIds', ['s1']);
    f.componentRef.setInput('studentNames', ['Nora Keller']);
    f.componentRef.setInput('gridId', 'g1');
    f.componentRef.setInput('appointment', appointment);
    await settle(f);
    return f;
  }

  async function form(save: () => Promise<unknown>) {
    await setup({ save });
    const f = TestBed.createComponent(CoachingForm);
    f.componentRef.setInput('studentIds', ['s1']);
    f.componentRef.setInput('studentNames', ['Nora Keller']);
    f.componentRef.setInput('gridId', 'g1');
    f.componentRef.setInput('appointment', ONCE);
    await settle(f);
    return f;
  }

  it.each([
    ['from_day', 'coaching.form.from', FROM],
    ['first_day', 'coaching.form.first', FIRST],
  ])('the form says %s next to its field until the field changes', async (message, field, text) => {
    const f = await form(() => refuse(message));
    await press(f, 'coaching.form.save');
    expect(errorOf(f, field)).toBe(text);
    expect(f.nativeElement.querySelectorAll('[data-e2e="coaching.form.error"]')).toHaveLength(1);
    expect(at(f, 'coaching.form.failed')).toBeNull();
    await type(f, field, '2026-11-06');
    expect(errorOf(f, field)).toBeUndefined();
  });

  it('a day refused after Trotzdem speichern leads back from the sheet to the field', async () => {
    const warning = { code: 'COACHING_WINDOW_NOT_ALLOWED' } as CoachingWarning;
    const answers = [() => Promise.resolve({ warnings: [warning] }), () => refuse('from_day')];
    const f = await form(() => answers.shift()!());
    await press(f, 'coaching.form.save');
    await type(f, 'coaching.sheet.reason', 'Elterngespräch');
    await press(f, 'coaching.sheet.confirm');
    expect(at(f, 'coaching.sheet')).toBeNull();
    expect(errorOf(f, 'coaching.form.from')).toBe(FROM);
  });

  it('Entfernen ab says a refused day next to the field, any other failure below', async () => {
    const answers = [() => refuse('from_day'), () => refuse('broken', GrpcStatus.INTERNAL)];
    await setup({ remove: () => answers.shift()!() });
    const f = TestBed.createComponent(CoachingSection);
    f.componentRef.setInput('appointments', [ONCE]);
    f.componentRef.setInput('enabled', true);
    f.componentRef.setInput('studentId', 's1');
    f.componentRef.setInput('studentName', 'Nora Keller');
    f.componentRef.setInput('gridId', 'g1');
    await settle(f);
    await press(f, 'coaching.item.delete');
    await press(f, 'coaching.delete.confirm');
    expect(at(f, 'coaching.delete.from.error')?.textContent.trim()).toBe(FROM);
    expect(at(f, 'coaching.failed')).toBeNull();
    await type(f, 'coaching.delete.from', '2026-11-06');
    expect(at(f, 'coaching.delete.from.error')).toBeNull();
    await press(f, 'coaching.delete.confirm');
    expect(at(f, 'coaching.delete.from.error')).toBeNull();
    expect(at(f, 'coaching.failed')).not.toBeNull();
  });

  it('Nur … entfernen sends the same appointment without the child from the day on, and says each refusal', async () => {
    const group: CoachingAppointment = {
      ...ONCE,
      repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY,
      lastDay: { year: 2027, month: 7, day: 2 },
      overrideReason: 'Abgesprochen',
      studentIds: ['s1', 's2'],
      studentNames: ['Nora Keller', 'Mael Wyss'],
    };
    const sent: { appointment: CoachingAppointment; opts: object }[] = [];
    const answers = [
      () => refuse('from_day'),
      () => refuse('last_day'),
      () => refuse('student', GrpcStatus.PERMISSION_DENIED),
      () => Promise.resolve({ warnings: [] }),
    ];
    await setup({
      save: (_key: string, appointment: CoachingAppointment, opts: object) => {
        sent.push({ appointment, opts });
        return answers.shift()!();
      },
    });
    const f = TestBed.createComponent(CoachingSection);
    f.componentRef.setInput('appointments', [group]);
    f.componentRef.setInput('enabled', true);
    f.componentRef.setInput('studentId', 's1');
    f.componentRef.setInput('studentName', 'Nora Keller');
    f.componentRef.setInput('gridId', 'g1');
    await settle(f);
    await press(f, 'coaching.item.delete');
    await type(f, 'coaching.delete.from', '2026-11-20');
    // A refused day, also one with no day of the appointment left, stands next to the field; anything else below.
    for (let day = 0; day < 2; day++) {
      await press(f, 'coaching.delete.one');
      expect(at(f, 'coaching.delete.from.error')?.textContent.trim()).toBe(FROM);
      expect(at(f, 'coaching.failed')).toBeNull();
    }
    await press(f, 'coaching.delete.one');
    expect(at(f, 'coaching.delete.from.error')).toBeNull();
    expect(at(f, 'coaching.failed')).not.toBeNull();
    await press(f, 'coaching.delete.one');
    expect(at(f, 'coaching.delete')).toBeNull();
    expect(at(f, 'coaching.failed')).toBeNull();
    expect(sent).toHaveLength(4);
    // Time, repetition, days and note go back as they are stored: the server then asks nothing about the others.
    expect(sent[3]).toEqual({
      appointment: { ...group, overrideReason: '', studentIds: ['s2'], studentNames: [] },
      opts: { fromDay: { year: 2026, month: 11, day: 20 } },
    });
  });

  it('the form shows the first day of a change to another weekday or repetition', async () => {
    await setup({ save: () => refuse('unused') });
    const f = TestBed.createComponent(CoachingForm);
    f.componentRef.setInput('studentIds', ['s1']);
    f.componentRef.setInput('studentNames', ['Nora Keller']);
    f.componentRef.setInput('gridId', 'g1');
    f.componentRef.setInput('appointment', {
      ...ONCE,
      weekday: 4,
      repeat: CoachingRepeat.COACHING_REPEAT_BIWEEKLY,
      firstDay: { year: 2026, month: 10, day: 22 },
      lastDay: undefined,
    });
    await settle(f);
    expect(at(f, 'coaching.form.next')).toBeNull();
    const weekday = at(f, 'coaching.form.weekday') as HTMLSelectElement;
    weekday.value = '3';
    weekday.dispatchEvent(new Event('change'));
    await settle(f);
    expect(at(f, 'coaching.form.next')!.textContent.trim()).toBe('Erster Termin: Mittwoch, 04.11.2026.');
    await type(f, 'coaching.form.from', '2026-11-05');
    expect(at(f, 'coaching.form.next')!.textContent.trim()).toBe('Erster Termin: Mittwoch, 11.11.2026.');
  });

  const windows = (...list: [string, number, string, string][]) => ({
    windows: () =>
      Promise.resolve(
        list.map(([id, weekday, startsAt, endsAt], i) => ({ id, weekday, startsAt, endsAt, position: i + 1 })),
      ),
  });
  const inWindow: CoachingAppointment = {
    ...ONCE,
    repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY,
    windowId: 'old',
    startsAt: '11:00',
    endsAt: '12:00',
    lastDay: { year: 2027, month: 7, day: 2 },
  };

  it.each([
    ['the window at the same time', [['new', 5, '11:00', '12:00']], { windowId: 'new', startsAt: '', endsAt: '' }],
    ['its own time', [['new', 5, '10:30', '11:30']], { windowId: '', startsAt: '11:00', endsAt: '12:00' }],
    ['the window it has', [['old', 5, '11:00', '12:00']], { windowId: 'old', startsAt: '', endsAt: '' }],
  ] as [string, [string, number, string, string][], object][])(
    'after a change of the time grid Ändern takes %s',
    async (_what, list, sent) => {
      const saved: CoachingAppointment[] = [];
      await setup({
        ...windows(...list),
        save: (_key: string, a: CoachingAppointment) => {
          saved.push(a);
          return Promise.resolve({ warnings: [] });
        },
      });
      const f = await openForm(inWindow);
      await press(f, 'coaching.form.save');
      expect(saved.at(-1)).toMatchObject(sent);
    },
  );

  it('a refused window stands next to the time', async () => {
    await setup({ ...windows(['old', 5, '11:00', '12:00']), save: () => refuse('window_id') });
    const f = await openForm(inWindow);
    await press(f, 'coaching.form.save');
    expect(errorOf(f, 'coaching.form.window')).toBe(
      'Dieses Zeitfenster gibt es im Zeitraster nicht mehr. Bitte eine Zeit wählen.',
    );
    expect(at(f, 'coaching.form.failed')).toBeNull();
  });

  it('a one-off turned into a weekly one has no last day', async () => {
    const saved: CoachingAppointment[] = [];
    await setup({
      save: (_key: string, a: CoachingAppointment) => {
        saved.push(a);
        return Promise.resolve({ warnings: [] });
      },
    });
    const f = await openForm(ONCE);
    const repeat = at(f, 'coaching.form.repeat') as HTMLSelectElement;
    repeat.value = String(CoachingRepeat.COACHING_REPEAT_WEEKLY);
    repeat.dispatchEvent(new Event('change'));
    await settle(f);
    expect((at(f, 'coaching.form.last') as HTMLInputElement).value).toBe('');
    await press(f, 'coaching.form.save');
    expect(saved.at(-1)).toMatchObject({ repeat: CoachingRepeat.COACHING_REPEAT_WEEKLY, lastDay: undefined });
  });

  it('offers the coaching windows beside the grid, and Eigene Zeit after one begins empty', async () => {
    OWN = [{ weekday: 2, startsAt: '12:15', endsAt: '12:45' }];
    const saved: CoachingAppointment[] = [];
    await setup({ save: (_k: string, a: CoachingAppointment) => (saved.push(a), Promise.resolve({ warnings: [] })) });
    const f = TestBed.createComponent(CoachingForm);
    f.componentRef.setInput('studentIds', ['s1']);
    f.componentRef.setInput('studentNames', ['Nora Keller']);
    f.componentRef.setInput('gridId', 'g1');
    await settle(f);
    const choose = async (id: string, value: string) => {
      const select = at(f, id) as HTMLSelectElement;
      select.value = value;
      select.dispatchEvent(new Event('change'));
      await settle(f);
    };
    expect(at(f, 'coaching.form.marked')!.textContent.trim()).toBe('Coaching-Fenster: Dienstag 12:15–12:45');
    await choose('coaching.form.weekday', '2');
    expect((at(f, 'coaching.form.window') as HTMLSelectElement).selectedOptions[0]!.textContent.trim()).toBe(
      '12:15–12:45 (Coaching-Fenster)',
    );
    expect(at(f, 'coaching.form.start')).toBeNull();
    await choose('coaching.form.window', '');
    expect((at(f, 'coaching.form.start') as HTMLInputElement).value).toBe('');
    await choose('coaching.form.window', '12:15-12:45');
    await type(f, 'coaching.form.first', '2026-11-03');
    await press(f, 'coaching.form.save');
    expect(saved.at(-1)).toMatchObject({ windowId: '', startsAt: '12:15', endsAt: '12:45' });
    OWN = [];
  });

  it('saves over hints without a reason, and says them beside a warning that asks for one', async () => {
    const hint = CoachingWarning.fromPartial({
      code: 'COACHING_OVERLAP',
      title: 'Prozentrechnen',
      weekday: 2,
      startsAt: '11:00',
      endsAt: '12:00',
      hint: true,
    });
    const absent = CoachingWarning.fromPartial({
      code: 'COACHING_NOT_PRESENT',
      studentId: 's1',
      studentName: 'Nora Keller',
      weekday: 2,
      startsAt: '12:15',
      endsAt: '12:45',
      hint: true,
    });
    const reasons: (string | undefined)[] = [];
    let list = [hint, absent];
    const f = await form(() => Promise.resolve({ warnings: list }));
    const api = TestBed.inject(CoachingAppointmentsApi) as unknown as {
      save: (k: string, a: object, o: { checkOnly?: boolean; overrideReason?: string }) => Promise<object>;
    };
    api.save = (_k, _a, o) => {
      if (!o.checkOnly) reasons.push(o.overrideReason);
      return Promise.resolve({ warnings: list });
    };
    await press(f, 'coaching.form.save');
    expect(at(f, 'coaching.sheet.reason')).toBeNull();
    expect(at(f, 'coaching.sheet.hints')!.textContent).toContain('Eigenes Modul des Coaches: Prozentrechnen (');
    expect(at(f, 'coaching.sheet.hints')!.textContent).toContain(
      'Nora Keller ist am Dienstag 12:15–12:45 laut Belegung nicht an der Schule.',
    );
    await press(f, 'coaching.sheet.confirm');
    expect(reasons).toEqual(['']);
    list = [CoachingWarning.fromPartial({ code: 'COACHING_WINDOW_NOT_ALLOWED' }), hint];
    await press(f, 'coaching.sheet.back');
    await press(f, 'coaching.form.save');
    expect(f.nativeElement.querySelectorAll('[data-e2e="coaching.sheet.warning"]')).toHaveLength(1);
    await press(f, 'coaching.sheet.confirm');
    expect(at(f, 'coaching.sheet.reason.error')).not.toBeNull();
    expect(reasons).toHaveLength(1);
  });
});
