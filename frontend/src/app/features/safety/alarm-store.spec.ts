import { TestBed } from '@angular/core/testing';
import {
  EvacuationGroup,
  EvacuationMark,
  EvacuationState,
  EvacuationWho,
  GetEvacuationResponse,
} from '../../../gen/schulkern/safety/v1/evacuation';
import { AttendanceNote } from '../../../gen/schulkern/safety/v1/attendance_types';
import { ALARM_DB, alarmOwner, dropAlarm } from '../../core/alarm-mark';
import { PageOwner } from '../../core/page-owner';
import { SessionEnd } from '../../core/session-end';
import { markToKeep, toKeep } from './alarm-kept';
import { AlarmStore, KEPT_MS } from './alarm-store';

/** Every value that lies in the database, as it lies there. */
async function raw(): Promise<{ store: string; value: unknown }[]> {
  if (!(await indexedDB.databases()).some((d) => d.name === ALARM_DB)) return [];
  const db = await new Promise<IDBDatabase | undefined>((resolve) => {
    const request = indexedDB.open(ALARM_DB);
    // It was going when it was listed: this test makes no new one.
    request.onupgradeneeded = () => request.transaction!.abort();
    request.onerror = () => resolve(undefined);
    request.onsuccess = () => resolve(request.result);
  });
  if (!db) return [];
  const out: { store: string; value: unknown }[] = [];
  for (const store of db.objectStoreNames)
    out.push(
      ...(await new Promise<unknown[]>((resolve) => {
        const request = db.transaction(store).objectStore(store).getAll();
        request.onsuccess = () => resolve(request.result);
      }).then((all) => all.map((value) => ({ store, value })))),
    );
  db.close();
  return out;
}

/** The text of a value with every byte of it. */
function text(value: unknown): string {
  if (value instanceof ArrayBuffer) return new TextDecoder('latin1').decode(value);
  if (ArrayBuffer.isView(value)) return new TextDecoder('latin1').decode(value);
  if (value instanceof CryptoKey) return `key ${value.extractable}`;
  if (value && typeof value === 'object') return Object.values(value).map(text).join(' ');
  return String(value);
}

describe('the store of a running alarm below the vault', () => {
  const bytes = (s: string) => new TextEncoder().encode(s);
  const as = (account: string) => {
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({ providers: [{ provide: PageOwner, useValue: { account } }] });
    return TestBed.inject(AlarmStore);
  };
  const lists = async (s: AlarmStore) => (await s.read()).lists.map((l) => new TextDecoder().decode(l.value));
  afterEach(async () => {
    vi.useRealTimers();
    dropAlarm();
    // The next test finds none.
    await new Promise((resolve) => (indexedDB.deleteDatabase(ALARM_DB).onsuccess = resolve));
  });

  it('gives a new page of the same person the list and the ticks in their order, and nobody else anything', async () => {
    const first = as('lukas');
    await first.putList('a', bytes('one'), undefined);
    await first.putList('a', bytes('two'), undefined);
    for (const id of ['z', 'b', 'k']) await first.addStep(id, bytes(id));
    await first.removeSteps(['b']);
    const second = as('lukas');
    expect(await lists(second)).toEqual(['two']);
    expect((await second.read()).steps.map((s) => s.id)).toEqual(['z', 'k']);

    expect(await as('petra').read()).toEqual({ lists: [], steps: [], leftMs: 0 });
    // Another account that keeps an alarm of its own takes nothing over.
    const petra = as('petra');
    await petra.putList('p', bytes('hers'), undefined);
    expect(await lists(petra)).toEqual(['hers']);
    expect((await petra.read()).steps).toEqual([]);
    expect(await as('lukas').read()).toEqual({ lists: [], steps: [], leftMs: 0 });
  });

  it('holds nothing that can be read in it: the values are sealed, and no script gets the key', async () => {
    const store = as('lukas');
    await store.putList('a', bytes('Mia R.'), undefined);
    await store.addStep('s', bytes('Mia R.'));
    const all = (await raw()).map(({ value }) => text(value)).join('\n');
    expect(all).toContain('key false');
    expect(all).not.toContain('Mia');
  });

  it('leaves out of the list what the device must not hold', () => {
    const person = {
      id: 'julia',
      name: 'Julia Widmer',
      fullName: 'Julia Widmer',
      className: '5./6. Klasse',
      who: EvacuationWho.EVACUATION_WHO_CHILD,
      group: EvacuationGroup.EVACUATION_GROUP_AWAY,
      note: AttendanceNote.ATTENDANCE_NOTE_MISSED_MORNING,
      state: EvacuationState.EVACUATION_STATE_PRESENT,
      reported: true,
      remark: 'Schnuppern',
      ticks: [{ id: 't', state: EvacuationState.EVACUATION_STATE_PRESENT, by: 'Petra Lang', clock: '14:01' }],
    };
    const kept = toKeep(
      GetEvacuationResponse.fromPartial({
        me: 'Lukas Meier',
        askName: 'Karin Tobler',
        evacuation: { id: 'a', startedBy: 'Claudia Schmid' },
        people: [person],
      }),
    );
    const wire = new TextDecoder().decode(GetEvacuationResponse.encode(kept).finish());
    for (const never of ['Widmer', 'Lang', 'Meier', 'Tobler', 'Schmid', 'Schnuppern'])
      expect(wire).not.toContain(never);
    expect(kept.people[0]).toMatchObject({ name: 'Julia W.', className: '5./6. Klasse', reported: false, note: 0 });
    expect(kept.people[0]!.ticks[0]!.by).toBe('Petra L.');
    expect(markToKeep(EvacuationMark.fromPartial({ firstName: 'Sara', lastName: 'Wenger' })).lastName).toBe('W');
  });

  it('ends: with the last list and tick, at the sign-out, before another account, and 12 hours after the last tick', async () => {
    let store = as('lukas');
    await store.putList('a', bytes('list'), undefined);
    await store.addStep('s', bytes('tick'));
    await store.dropList('a');
    expect(await raw()).not.toHaveLength(0);
    await store.removeSteps(['s']);
    expect([alarmOwner(), await raw()]).toEqual(['', []]);

    await store.putList('a', bytes('list'), undefined);
    dropAlarm('lukas');
    expect(await lists(store)).toEqual(['list']);
    dropAlarm('petra');
    // A new alarm begins at once: what was dropped takes nothing of it along.
    await store.putList('n', bytes('new'), undefined);
    expect(await lists(store)).toEqual(['new']);
    dropAlarm();
    expect([alarmOwner(), await raw()]).toEqual(['', []]);

    // The server ended the session: the list goes, what waits stays.
    await store.putList('a', bytes('list'), undefined);
    await store.addStep('s', bytes('tick'));
    await store.dropLists();
    const left = await store.read();
    expect([left.lists.length, left.steps.length]).toEqual([0, 1]);

    vi.useFakeTimers({ now: new Date('2027-01-12T13:00:00Z'), toFake: ['Date'] });
    store = as('lukas');
    await store.putList('a', bytes('list'), Date.now());
    // Reading the list later prolongs nothing.
    vi.setSystemTime(new Date('2027-01-12T20:00:00Z'));
    await store.putList('a', bytes('list'), undefined);
    await store.putList('a', bytes('list'), new Date('2027-01-12T12:50:00Z').getTime());
    vi.setSystemTime(new Date('2027-01-12T13:00:00Z').getTime() + KEPT_MS - 1);
    expect(await store.read()).toMatchObject({ lists: [{ id: 'a' }], leftMs: 1 });
    vi.setSystemTime(new Date('2027-01-12T13:00:00Z').getTime() + KEPT_MS);
    expect(await lists(store)).toEqual([]);
    expect((await store.read()).steps).toHaveLength(1);

    // A tick that is written while the last list goes is not lost with it.
    await store.removeSteps(['s']);
    await store.putList('a', bytes('list'), undefined);
    void store.dropList('a');
    await store.addStep('w', bytes('tick'));
    store = as('lukas');
    expect((await store.read()).steps.map((s) => s.id)).toEqual(['w']);
    await store.removeSteps(['w']);
    expect([alarmOwner(), await raw()]).toEqual(['', []]);

    // What was asked before she signed out and waited its turn is not written after it.
    void store.putList('a', bytes('one'), undefined);
    const late = store.addStep('t', bytes('two'));
    dropAlarm();
    await late;
    expect([alarmOwner(), await raw()]).toEqual(['', []]);

    // After she has signed out no late answer fills it again.
    dropAlarm();
    await TestBed.inject(SessionEnd).end('left');
    await store.putList('a', bytes('late'), undefined);
    expect([alarmOwner(), await raw()]).toEqual(['', []]);
  });
});
