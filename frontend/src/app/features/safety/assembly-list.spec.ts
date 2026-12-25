import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import {
  EvacuationGroup,
  EvacuationKind,
  EvacuationPerson,
  EvacuationState,
  EvacuationWho,
  GetEvacuationResponse,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { I18n } from '../../core/i18n/i18n';
import { AlarmDesk, AlarmView } from './alarm-desk';
import { alarmDictionary } from './alarm.i18n';
import { AssemblyList } from './assembly-list';
import { attendanceDictionary } from './attendance.i18n';

const THERE = EvacuationState.EVACUATION_STATE_PRESENT;
const OPEN = EvacuationState.EVACUATION_STATE_OPEN;

describe('AssemblyList', () => {
  const people = signal<readonly EvacuationPerson[]>([]);
  const current = signal(true);
  const connected = signal(true);
  const waiting = signal(0);
  const kind = signal(EvacuationKind.EVACUATION_KIND_DRILL);
  const local = signal(false);
  const ticks: string[] = [];
  let fixture: ComponentFixture<AssemblyList>;

  const person = (id: string, more: Partial<EvacuationPerson> = {}) =>
    EvacuationPerson.fromPartial({
      id,
      name: id,
      who: EvacuationWho.EVACUATION_WHO_CHILD,
      group: EvacuationGroup.EVACUATION_GROUP_EXPECTED,
      state: OPEN,
      ...more,
    });
  const set = (id: string, state: EvacuationState) =>
    people.update((all) => all.map((p) => (p.id === id ? { ...p, state } : p)));
  const view = (): AlarmView => {
    const answer = GetEvacuationResponse.fromPartial({
      evacuation: { id: 'a', since: '14:00', kind: kind() },
      clock: '14:07',
    });
    return { alarm: answer.evacuation!, answer, people: people(), local: local(), current: current() };
  };
  const show = async () => {
    fixture.componentRef.setInput('view', view());
    fixture.detectChanges();
    await Promise.resolve();
    fixture.detectChanges();
  };
  const root = () => fixture.nativeElement as HTMLElement;
  const rows = (where: string) =>
    [...root().querySelectorAll(`[data-e2e="alarm.${where}.person"] strong`)].map((e) => e.textContent!.trim());
  const at = (id: string) => root().querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  /** A tap on whoever is drawn in this place now. */
  const tap = async (place: number) => {
    root().querySelectorAll('[data-e2e="alarm.missing.person"]')[place]!.querySelector('button')!.click();
    await show();
  };

  beforeEach(async () => {
    vi.useFakeTimers();
    ticks.length = 0;
    current.set(true);
    connected.set(true);
    waiting.set(0);
    kind.set(EvacuationKind.EVACUATION_KIND_DRILL);
    local.set(false);
    people.set(['Ada', 'Ben', 'Cleo', 'Dan'].map((id) => person(id)));
    const desk = {
      connected,
      waiting,
      refused: signal(''),
      tooLate: signal(false),
      tick: async (_: string, id: string, state: EvacuationState) => {
        ticks.push(`${id} ${state}`);
        set(id, state);
      },
    };
    TestBed.configureTestingModule({ providers: [{ provide: AlarmDesk, useValue: desk }] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await Promise.all([i18n.register('alarm', alarmDictionary), i18n.register('attendance', attendanceDictionary)]);
    fixture = TestBed.createComponent(AssemblyList);
    await show();
  });
  afterEach(() => vi.useRealTimers());

  it('takes a double tap for one, and keeps the rows while she taps down the list', async () => {
    await tap(0);
    await tap(0);
    expect(ticks).toEqual([`Ada ${THERE}`]);
    expect(rows('missing')).toEqual(['Ada', 'Ben', 'Cleo', 'Dan']);
    vi.advanceTimersByTime(300);
    await show();
    await tap(1);
    expect(ticks).toEqual([`Ada ${THERE}`, `Ben ${THERE}`]);
    // She has stopped: whoever is there goes to the others.
    vi.advanceTimersByTime(1000);
    await show();
    expect(rows('missing')).toEqual(['Cleo', 'Dan']);
    expect(rows('there')).toEqual(['Ada', 'Ben']);
    // Half a second after her tap she can take it back in its place.
    vi.advanceTimersByTime(1000);
    await show();
    await tap(0);
    vi.advanceTimersByTime(600);
    await show();
    await tap(0);
    expect(ticks.slice(2)).toEqual([`Cleo ${THERE}`, `Cleo ${OPEN}`]);
  });

  it('does nothing for a tap on a row that a colleague has just moved under the finger', async () => {
    set('Ada', THERE);
    await show();
    expect(rows('missing')[0]).toBe('Ben');
    await tap(0);
    expect(ticks).toEqual([]);
    vi.advanceTimersByTime(500);
    await show();
    await tap(0);
    expect(ticks).toEqual([`Ben ${THERE}`]);
    // The note about the network pushes everybody down.
    connected.set(false);
    await show();
    await tap(1);
    expect(ticks).toHaveLength(1);
    // While she taps, what a colleague does moves nothing.
    set('Cleo', THERE);
    await show();
    expect(rows('missing')).toEqual(['Ben', 'Cleo', 'Dan']);
  });

  it('lets the rows rest when the numbers to call appear, and when the note goes that nobody was told', async () => {
    for (const change of [
      () => kind.set(EvacuationKind.EVACUATION_KIND_EMERGENCY),
      () => local.set(true),
      () => local.set(false),
    ]) {
      change();
      await show();
      await tap(0);
      expect(ticks).toEqual([]);
      vi.advanceTimersByTime(500);
      await show();
    }
    await tap(0);
    expect(ticks).toEqual([`Ada ${THERE}`]);
  });

  it('says that all are there only of a list of now, and why the alarm cannot be ended', async () => {
    people.update((all) => all.map((p) => ({ ...p, state: THERE })));
    await show();
    expect(at('alarm.allThere')).not.toBeNull();
    expect(at('alarm.end')!.hasAttribute('disabled')).toBe(false);
    for (const [online, waits, words] of [
      [false, 0, 'Beenden geht erst wieder mit Netz.'],
      [true, 2, 'Beenden geht, sobald deine Haken übertragen sind.'],
      [true, 0, 'Die Liste ist nicht von jetzt. Beenden geht, sobald sie wieder geladen ist.'],
    ] as const) {
      connected.set(online);
      waiting.set(waits);
      current.set(false);
      await show();
      expect(at('alarm.allThere')).toBeNull();
      expect(at('alarm.open')!.textContent!.trim()).toBe('0');
      expect(at('alarm.head')!.textContent).toContain('Stand 14:07.');
      expect(at('alarm.waiting')?.textContent!.trim()).toBe(waits ? '2 Einträge warten.' : undefined);
      expect(at('alarm.end')!.hasAttribute('disabled')).toBe(true);
      expect(at('alarm.end.off')!.textContent!.trim()).toBe(words);
    }
  });

  it('names whoever was there in the drill among the missing, wherever she stands', async () => {
    const hint = '14:02';
    people.set([
      person('Sara', { group: EvacuationGroup.EVACUATION_GROUP_ADDED, hint }),
      person('Levin', { group: EvacuationGroup.EVACUATION_GROUP_AWAY, hint }),
      person('Leo', { group: EvacuationGroup.EVACUATION_GROUP_AWAY }),
      person('Lea', { group: EvacuationGroup.EVACUATION_GROUP_AWAY, missed: true }),
    ]);
    await show();
    expect(rows('missing')).toEqual(['Sara', 'Levin', 'Lea']);
    expect(rows('beside')).toEqual(['Leo']);
    expect(at('alarm.open')!.textContent!.trim()).toBe('3');
    expect(at('alarm.missing')!.textContent).toContain('in der Übung als fehlend gemeldet');
  });
});
