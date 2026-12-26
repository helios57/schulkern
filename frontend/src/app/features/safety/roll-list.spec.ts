import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  FinishRollCallRequest,
  GetRollCallChildResponse,
  RollCallEntry,
  RollCallList,
  RollCallMark,
  RollCallState,
} from '../../../gen/schulkern/safety/v1/roll_call';
import { MissingOutcome } from '../../../gen/schulkern/safety/v1/missing';
import { I18n } from '../../core/i18n/i18n';
import { ListSearch } from '../../core/lists/search';
import { SessionStore } from '../../core/rpc/session.store';
import { attendanceDictionary } from './attendance.i18n';
import { missingDictionary } from './missing.i18n';
import { RollDesk } from './roll-desk';
import { rollDictionary } from './roll.i18n';
import { RollList } from './roll-list';
import { RollApi } from './roll.api';

const S = RollCallState;
const entry = (name: string, state: RollCallState, more: Partial<RollCallEntry> = {}) =>
  RollCallEntry.fromPartial({ studentId: name, name, state, ...more });

/** The check-in of a level (UJ-09.S1, S11, S50, S98, S99): what each tap says, and what stands before *Fertig*. */
describe('RollList', () => {
  const said: Omit<RollCallMark, 'id' | 'agoMs'>[] = [];
  const finished: Omit<FinishRollCallRequest, 'idempotencyKey'>[] = [];
  let finish: () => Promise<void>;
  let child: () => Promise<GetRollCallChildResponse>;

  async function show(list: Partial<RollCallList>, more: Record<string, unknown> = {}) {
    said.length = finished.length = 0;
    finish = () => Promise.resolve();
    child = () => Promise.resolve(GetRollCallChildResponse.fromPartial({ fullName: 'Leo Keller' }));
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SessionStore, useValue: { name: signal('Lukas Meier'), view: signal(Role.ROLE_TEACHER) } },
        {
          provide: RollDesk,
          useValue: {
            connected: signal(true),
            waiting: signal(0),
            of: () => [],
            add: (_day: unknown, _part: number, mark: Omit<RollCallMark, 'id' | 'agoMs'>) => said.push(mark),
          },
        },
        {
          provide: RollApi,
          useValue: {
            finish: (r: Omit<FinishRollCallRequest, 'idempotencyKey'>) => (finished.push(r), finish()),
            child: () => child(),
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('roll', rollDictionary);
    await i18n.register('missing', missingDictionary);
    await i18n.register('attendance', attendanceDictionary);
    const fixture = TestBed.createComponent(RollList);
    const inputs = { day: { year: 2027, month: 1, day: 11 }, part: 1, siteId: 's', clock: '08:10', ...more };
    for (const [k, v] of Object.entries(inputs)) fixture.componentRef.setInput(k, v);
    fixture.componentRef.setInput('search', new ListSearch());
    fixture.componentRef.setInput(
      'list',
      RollCallList.fromPartial({ levelId: 'p', levelName: 'Primarschule', mayTick: true, mayFinish: true, ...list }),
    );
    fixture.autoDetectChanges();
    const el: HTMLElement = fixture.nativeElement;
    const settle = async () => {
      for (let i = 0; i < 4; i++) await fixture.whenStable();
    };
    await settle();
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const text = (id: string) => all(id)[0]?.textContent.replace(/\s+/g, ' ').trim();
    const click = async (id: string, n = 0) => {
      all(id)[n]!.click();
      await settle();
    };
    const type = async (id: string, value: string) => {
      const input = all(id)[0] as HTMLInputElement;
      input.value = value;
      input.dispatchEvent(new Event(input instanceof HTMLSelectElement ? 'change' : 'input'));
      await settle();
    };
    return { all, text, click, type, settle };
  }

  it('where everybody is there at first a tap makes a child missing, where each is ticked it takes the tick back', async () => {
    const present = await show({
      ticking: false,
      entries: [entry('Leo K.', S.ROLL_CALL_STATE_HERE, { marks: ['m'] })],
    });
    await present.click('roll.tick');
    expect(said).toEqual([
      {
        studentId: 'Leo K.',
        state: S.ROLL_CALL_STATE_MISSING,
        arrived: '',
        lastSeen: '',
        replaces: ['m'],
        decides: false,
      },
    ]);
    TestBed.resetTestingModule();
    const ticking = await show({
      ticking: true,
      entries: [entry('Leo K.', S.ROLL_CALL_STATE_HERE), entry('Mael W.', S.ROLL_CALL_STATE_OPEN)],
    });
    expect(ticking.text('roll.status')).toBe('1 von 2 da');
    await ticking.click('roll.tick');
    await ticking.click('roll.tick', 1);
    expect(said.map((m) => m.state)).toEqual([S.ROLL_CALL_STATE_OPEN, S.ROLL_CALL_STATE_HERE]);
  });

  it('has an e in place of the box of whoever is reported absent, and Fertig names only the ones who are awaited', async () => {
    const page = await show({
      ticking: true,
      parentsWait: true,
      entries: [
        entry('Emma V.', S.ROLL_CALL_STATE_EXCUSED),
        entry('Leo K.', S.ROLL_CALL_STATE_OPEN),
        entry('Mael W.', S.ROLL_CALL_STATE_OPEN, { from: '10:15' }),
        entry('Tim A.', S.ROLL_CALL_STATE_AWAY),
      ],
    });
    expect(page.text('roll.excused')).toBe('e');
    expect(page.all('roll.tick')).toHaveLength(2);
    await page.click('roll.finish');
    expect(finished).toEqual([]);
    expect(page.text('roll.ask.names')).toBe('Leo K.');
    expect(page.text('roll.ask.told')).toContain('erst, wenn jemand');
    finish = () => Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'stale'));
    await page.click('roll.ask.yes');
    expect(finished).toEqual([{ part: 1, siteId: 's', levelId: 'p', missingIds: ['Leo K.'] }]);
    expect(page.text('roll.failed')).toContain('Jemand hat inzwischen etwas geändert');
  });

  it('says no number to a reader who does not see everybody, and the same sentence to everybody who cannot finish the list', async () => {
    const page = await show(
      { mayFinish: false, entries: [entry('Leo K.', S.ROLL_CALL_STATE_OPEN)] },
      { numbers: false },
    );
    expect(page.all('roll.status')).toHaveLength(0);
    expect(page.all('roll.finish')).toHaveLength(0);
    expect(page.text('roll.others')).toBe('Fertig machen kann die Liste das Team der Stufe oder das Sekretariat.');
  });

  it('shows the open case of a child on a list that is not finished too, with the box to tick her', async () => {
    const page = await show({
      ticking: false,
      entries: [entry('Leo K.', S.ROLL_CALL_STATE_MISSING, { caseId: 'c', parentsWait: true })],
    });
    expect([page.all('roll.case').length, page.all('roll.parentsWait').length]).toEqual([1, 1]);
    await page.click('roll.tick');
    expect(said).toMatchObject([{ state: S.ROLL_CALL_STATE_HERE }]);
    await page.click('roll.finish');
    expect(page.text('roll.ask.names')).toBe('Leo K.');
  });

  it('reports a child who is open on a finished list, after a question that says who hears of it', async () => {
    const page = await show({
      done: '08:12',
      doneBy: 'Lukas Meier',
      entries: [
        entry('Leo K.', S.ROLL_CALL_STATE_OPEN, { from: '10:00', awayNow: true }),
        entry('Noah S.', S.ROLL_CALL_STATE_OPEN, { marks: ['m'] }),
        entry('Mael W.', S.ROLL_CALL_STATE_MISSING),
      ],
    });
    expect([page.all('roll.isHere').length, page.all('roll.lacks').length]).toEqual([3, 2]);
    await page.click('roll.lacks');
    expect(page.text('roll.lacks.ask')).toContain('Dieses Kind wird im Moment nicht erwartet.');
    expect(said).toEqual([]);
    await page.click('roll.lacks'); // the one of Noah: the question moves to him
    expect(page.text('roll.lacks.ask')).toContain('Die Eltern werden sofort informiert.');
    await page.click('roll.lacks.yes');
    expect(said).toMatchObject([{ studentId: 'Noah S.', state: S.ROLL_CALL_STATE_MISSING, replaces: ['m'] }]);
  });

  it('gives an open child back with the second tap, also where everybody is there at first', async () => {
    const page = await show({
      ticking: false,
      entries: [entry('Leo K.', S.ROLL_CALL_STATE_HERE, { from: '10:00', startsOpen: true })],
    });
    await page.click('roll.tick');
    expect(said).toMatchObject([{ state: S.ROLL_CALL_STATE_OPEN }]);
  });

  it('names in the question before the end whose case was closed with where the child is', async () => {
    const page = await show({
      entries: [
        entry('Leo K.', S.ROLL_CALL_STATE_OPEN, {
          answer: MissingOutcome.MISSING_OUTCOME_EXCUSED,
          answered: '08:20',
        }),
        entry('Mael W.', S.ROLL_CALL_STATE_OPEN, {
          answer: MissingOutcome.MISSING_OUTCOME_WITH_PARENT,
          answered: '08:25',
        }),
      ],
    });
    expect(page.text('roll.meta')).toBe('Fall um 08:20 geschlossen: entschuldigt');
    await page.click('roll.finish');
    expect(page.text('roll.ask.names')).toBe(
      'Leo K. Fall um 08:20 geschlossen: entschuldigt Mael W. Fall um 08:25 geschlossen: bei den Eltern',
    );
  });

  it('names a child about whom two people differ with both words, and is not finished before somebody says which holds', async () => {
    const differ = {
      seenBy: 'Daniel Ryser',
      seen: '08:03',
      missedBy: 'Petra Lang',
      missed: '08:05',
      marks: ['a', 'b'],
    };
    const page = await show({
      entries: [entry('Leo K.', S.ROLL_CALL_STATE_MISSING, differ), entry('Emma V.', S.ROLL_CALL_STATE_MISSING)],
    });
    const both = 'Daniel Ryser hat Leo K. um 08:03 gesehen, Petra Lang hat Leo K. um 08:05 als fehlend markiert.';
    expect(page.text('roll.differ')).toBe(both);
    await page.click('roll.finish');
    expect(page.text('roll.ask.differ')).toContain(`${both} Was gilt?`);
    expect((page.all('roll.ask.yes')[0] as HTMLButtonElement).disabled).toBe(true);
    await page.click('roll.differ.lacks');
    await page.click('roll.differ.here');
    expect(said).toMatchObject([
      { studentId: 'Leo K.', state: S.ROLL_CALL_STATE_MISSING, replaces: ['a', 'b'], decides: true },
      { studentId: 'Leo K.', state: S.ROLL_CALL_STATE_HERE, replaces: ['a', 'b'], decides: true },
    ]);
    expect(finished).toHaveLength(0);
  });

  it('asks about them on a finished list too, where one tap decides', async () => {
    const differ = { seenBy: 'Daniel Ryser', seen: '08:14', missedBy: 'Petra Lang', missed: '08:15', caseId: 'c' };
    const page = await show({
      done: '08:12',
      entries: [entry('Leo K.', S.ROLL_CALL_STATE_MISSING, differ), entry('Emma V.', S.ROLL_CALL_STATE_HERE)],
    });
    expect(['roll.differ', 'roll.missing', 'roll.isHere'].map((id) => page.all(id).length)).toEqual([1, 1, 0]);
    await page.click('roll.decide.here');
    await page.click('roll.decide.lacks');
    expect(said).toMatchObject([
      { studentId: 'Leo K.', state: S.ROLL_CALL_STATE_HERE, decides: true },
      { studentId: 'Leo K.', state: S.ROLL_CALL_STATE_MISSING, decides: true },
    ]);
  });

  it('shows an absence and the mark of somebody together, and asks nothing about whoever has an answer', async () => {
    const page = await show({
      entries: [
        entry('Leo K.', S.ROLL_CALL_STATE_EXCUSED, { missedBy: 'Petra Lang', missed: '08:05' }),
        entry('Emma V.', S.ROLL_CALL_STATE_OPEN, { accounted: true }),
      ],
    });
    expect(page.text('roll.meta')).toBe('entschuldigt · von Petra Lang um 08:05 als fehlend markiert');
    expect(page.all('roll.differ')).toHaveLength(0);
    await page.click('roll.finish');
    expect(finished).toHaveLength(1);
  });

  it('takes on a finished list who has come and who is gone, and nothing else', async () => {
    const page = await show({
      done: '08:12',
      doneBy: 'Lukas Meier',
      mayFinish: false,
      entries: [
        entry('Lea P.', S.ROLL_CALL_STATE_HERE),
        entry('Samuel R.', S.ROLL_CALL_STATE_MISSING, { marks: ['x'], caseId: 'c', parentsWait: true }),
      ],
    });
    expect(page.all('roll.tick')).toHaveLength(0);
    expect(page.all('roll.case')).toHaveLength(1);
    await page.click('roll.isHere');
    await page.type('roll.arrived', '8.35');
    await page.click('roll.arrived.save');
    expect(said).toEqual([]);
    await page.type('roll.arrived', '08:35');
    await page.click('roll.arrived.save');
    await page.click('roll.gone');
    await page.type('roll.gone.who', 'Lea P.');
    await page.type('roll.gone.seen', '10:00, Pausenplatz ');
    await page.click('roll.gone.report');
    expect(said).toEqual([
      {
        studentId: 'Samuel R.',
        state: S.ROLL_CALL_STATE_HERE,
        arrived: '08:35',
        lastSeen: '',
        replaces: ['x'],
        decides: false,
      },
      {
        studentId: 'Lea P.',
        state: S.ROLL_CALL_STATE_MISSING,
        arrived: '',
        lastSeen: '10:00, Pausenplatz',
        replaces: [],
        decides: false,
      },
    ]);
  });

  it('opens the window of a child, which says when nobody may read more and takes the time at which she came', async () => {
    const page = await show({ ticking: true, entries: [entry('Leo K.', S.ROLL_CALL_STATE_OPEN)] });
    child = () => Promise.reject(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'));
    await page.click('roll.name');
    expect(page.text('roll.child.failed')).toBe('Die Angaben zu diesem Kind sieht sein Team.');
    await page.click('roll.child.close');
    expect(page.all('roll.child')).toHaveLength(0);
    child = () =>
      Promise.resolve(
        GetRollCallChildResponse.fromPartial({
          fullName: 'Leo Keller',
          persons: [{ name: 'Mirjam Keller', phones: ['+41790001122'], mayFetch: true }, { name: 'Ruth Keller' }],
          notTo: ['Peter Muster'],
          mayOpenInfo: true,
        }),
      );
    await page.click('roll.name');
    expect(page.text('roll.child.name')).toBe('Leo Keller');
    expect(page.text('roll.child.notTo')).toBe('Nicht mitgeben an: Peter Muster');
    expect(page.all('roll.child.fetch')).toHaveLength(1);
    expect(page.all('roll.child.info')).toHaveLength(0);
    await page.type('roll.child.arrived', '08:35');
    await page.click('roll.child.arrived.save');
    expect(said).toMatchObject([{ state: S.ROLL_CALL_STATE_HERE, arrived: '08:35' }]);
    expect(page.all('roll.child')).toHaveLength(0);
  });
});
