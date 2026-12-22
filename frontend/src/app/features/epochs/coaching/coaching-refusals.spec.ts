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
          list: () => Promise.resolve({ markedWindowIds: [] }),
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
});
