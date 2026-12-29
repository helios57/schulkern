import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import {
  GetTeamDayRequest,
  GetTeamDayResponse,
  TeamBlockState,
  TeamDuty,
  TeamWarning,
} from '../../../../gen/schulkern/epochs/v1/teamday';
import { ModuleCheckIn } from '../../../../gen/schulkern/epochs/v1/daysheet';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';
import { DaySheetApi } from './day-sheet.api';
import { TeamDayApi } from './team-day.api';
import { TeamDayPage } from './team-day.page';

const {
  TEAM_BLOCK_STATE_OFF: OFF,
  TEAM_BLOCK_STATE_HERE: HERE,
  TEAM_BLOCK_STATE_ELSEWHERE: ELSEWHERE,
  TEAM_BLOCK_STATE_AWAY: AWAY,
} = TeamBlockState;
const date = { year: 2027, month: 1, day: 11 };
const LESSON = ModuleCheckIn.fromPartial({
  offeringId: 'sport',
  title: 'Turnen',
  mine: true,
  mayTick: true,
  children: [{ studentId: 'n', name: 'Noah S.' }],
});

const sport = TeamDuty.fromPartial({
  id: 'sport',
  replacedId: 'petra',
  title: 'Turnen',
  startsAt: '10:25',
  endsAt: '11:10',
  open: true,
});

const day = (change: Parameters<typeof GetTeamDayResponse.fromPartial>[0] = {}) =>
  GetTeamDayResponse.fromPartial({
    epochs: [{ id: 'e3', number: 3 }],
    epoch: { id: 'e3', number: 3 },
    date,
    sites: [
      { id: 's1', name: 'Lernwil' },
      { id: 's2', name: 'Spielhausen' },
    ],
    levels: [{ id: 'l1', name: 'Primarschule' }],
    siteId: 's1',
    levelId: 'l1',
    windows: [
      { id: 'w1', position: 1, number: 1, startsAt: '08:30', endsAt: '09:15' },
      { id: 'w2', position: 2, number: 2, startsAt: '10:25', endsAt: '11:10' },
    ],
    people: [
      {
        personId: 'petra',
        userId: 'petra',
        name: 'Petra L.',
        awaySeen: '10:25–11:10',
        cells: [
          { windowId: 'w1', state: HERE },
          { windowId: 'w2', state: AWAY, duties: [sport] },
        ],
      },
      {
        personId: 'lukas',
        userId: 'lukas',
        name: 'Lukas M.',
        me: true,
        cells: [
          { windowId: 'w1', state: OFF },
          { windowId: 'w2', state: ELSEWHERE, place: 'Spielhausen' },
        ],
        reminders: [{ startsAt: '16:00', title: 'Besprechung', with: ['Petra L.'], meetingId: 'm1' }],
      },
    ],
    present: 1,
    open: [{ duty: sport, away: ['Petra L.'], free: [{ id: 'simon', name: 'Simon H.' }] }],
    staff: [
      { id: 'lukas', name: 'Lukas M.' },
      { id: 'petra', name: 'Petra L.' },
    ],
    substitutes: [
      { id: 'simon', name: 'Simon H.' },
      { id: 'lukas', name: 'Lukas M.' },
    ],
    mayEnter: true,
    ...change,
  });

// UJ-17.S245 to S249: the view Team of the day sheet.
describe('TeamDayPage', () => {
  beforeEach(() => localStorage.clear());

  async function show(answer = day(), today = date, view = Role.ROLE_SECRETARY) {
    const asked: GetTeamDayRequest[] = [];
    const changes = signal(0);
    const versions: (bigint | string)[] = [];
    const calls: unknown[] = [];
    let refuse = '';
    let held: Promise<void> | undefined;
    let warnings: TeamWarning[] = [];
    const call = (...what: unknown[]) => {
      calls.push(what);
      return refuse ? Promise.reject(new GrpcError(GrpcStatus.ABORTED, refuse)) : Promise.resolve();
    };
    const api = {
      changes,
      day: (q: GetTeamDayRequest) => {
        asked.push(q);
        if (q.siteId === 'gone') return Promise.reject(new GrpcError(GrpcStatus.NOT_FOUND, 'site'));
        const now = { ...GetTeamDayResponse.fromPartial(answer), siteId: q.siteId || 's1' };
        return held ? held.then(() => now) : Promise.resolve(now);
      },
      substitute: (_: unknown, ...a: unknown[]) => call('substitute', ...a).then(() => (a.at(-1) ? [] : warnings)),
      away: (id: string, _: unknown, ...a: unknown[]) => call('away', id, ...a),
      meeting: (m: { title: string; startsAt: string; userIds: string[] }) =>
        call(m.title, m.startsAt, m.userIds).then(() => []),
      removeMeeting: (m: { id: string }) => call('remove', m.id),
      takeBack: (_: unknown, id: string) => call('takeBack', id),
      note: (n: { userId: string; text: string; expectedVersion: bigint }) => {
        versions.push(n.expectedVersion);
        return call('note', n.userId, n.text);
      },
    };
    const session = {
      me: signal({ userId: 'lukas', today }),
      view: signal(view),
      chores: signal(false),
      features: signal(['epochs']),
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: TeamDayApi, useValue: api },
        { provide: SessionStore, useValue: session },
        { provide: DaySheetApi, useValue: { changes: signal(0), modules: () => Promise.resolve([LESSON]) } },
      ],
    });
    await TestBed.inject(I18n).register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(TeamDayPage);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
    const settle = () => fixture.whenStable();
    return {
      el,
      asked,
      calls,
      all,
      versions,
      /** Somebody else changed the day, and the page reads it again. */
      live: async (change: (d: GetTeamDayResponse) => void) => {
        change(answer);
        changes.update((n) => n + 1);
        await settle();
      },
      refuse: (why: string) => (refuse = why),
      /** The next answers wait for this. */
      hold: (until: Promise<void>) => (held = until),
      warn: (list: TeamWarning[]) => (warnings = list),
      text: (id: string) => all(id).map((e) => e.textContent!.replace(/\s+/g, ' ').trim()),
      click: async (id: string, n = 0) => {
        all(id)[n]!.click();
        await settle();
      },
      set: async (id: string, value: string, event = 'input', n = 0) => {
        const field = all(id)[n] as HTMLInputElement;
        field.value = value;
        field.dispatchEvent(new Event(event));
        await settle();
      },
    };
  }

  it('names what is dropped without a reason any more, and only who may takes it back', async () => {
    const dropped = [
      { offeringId: 'werken', title: 'Werken', startsAt: '08:30', endsAt: '09:15', teachers: ['Petra L.'] },
      { offeringId: 'own', unnamed: true, startsAt: '10:25', endsAt: '11:10', teachers: ['Lukas M.'] },
    ];
    const reads = await show(day({ dropped }));
    expect(reads.text('td.dropped.what')).toEqual(['Werken, 08:30–09:15', 'Angebot, 10:25–11:10']);
    expect(reads.text('td.dropped.who')).toEqual(['Petra L.', 'Lukas M.']);
    expect(reads.all('td.dropped.back')).toHaveLength(0);
    TestBed.resetTestingModule();
    const over = await show(day({ dropped, mayTakeBack: true }), { year: 2027, month: 1, day: 12 });
    expect(over.all('td.dropped.back')).toHaveLength(0);
    TestBed.resetTestingModule();
    const p = await show(day({ dropped, mayTakeBack: true }));
    await p.click('td.dropped.back');
    expect(p.calls).toEqual([['takeBack', 'werken']]);
    await p.live((d) => (d.dropped = []));
    expect(p.all('td.dropped')).toHaveLength(0);
  });

  it('says of every block how somebody is in it, in words beside the colour', async () => {
    const p = await show();
    expect(p.text('td.present')).toEqual(['1 Person ist da']);
    // The own row stands first.
    expect(p.text('td.cell')).toEqual([
      'arbeitet nicht',
      'Spielhausen',
      '1 da, nicht eingeteilt',
      'nicht da Turnen offen',
    ]);
    expect(p.all('td.cell').map((c) => c.dataset['look'])).toEqual(['off', 'elsewhere', 'here', 'away']);
    expect(p.text('td.remind')[0]).toBe('16:00 Besprechung mit Petra L.');
    expect(p.text('td.open.what')).toEqual(['Turnen, 10:25–11:10']);
    expect(p.text('td.open.free')).toEqual(['Da und nicht eingeteilt: Simon H.']);
  });

  it('enters a substitute, who is not there and the notes of the office', async () => {
    const p = await show();
    await p.set('td.sub', 'simon', 'change');
    await p.click('td.sub.save');
    await p.click('td.edit', 1);
    expect((p.all('td.away.window') as HTMLInputElement[]).map((b) => b.checked)).toEqual([false, true]);
    await p.click('td.away.window');
    await p.click('td.away.save');
    await p.set('td.dayNote', 'Feueralarm');
    await p.click('td.dayNote.save');
    // Both blocks are the whole day.
    expect(p.calls).toEqual([
      ['substitute', 'sport', 'petra', 'simon', '', false],
      ['away', 'petra', true, [], '10:25–11:10'],
      ['note', '', 'Feueralarm'],
    ]);
    expect(p.all('td.panel')).toEqual([]);
  });

  it('asks before it stores a substitute who has something else or does not work then', async () => {
    const p = await show();
    p.warn([
      TeamWarning.fromPartial({ name: 'Simon Hunziker', startsAt: '10:25', children: ['Lia'] }),
      TeamWarning.fromPartial({ name: 'Simon Hunziker', outside: true, weekday: 1, part: 3 }),
    ]);
    await p.set('td.sub', 'simon', 'change');
    await p.click('td.sub.save');
    expect(p.text('td.warning')[0]).toContain('Simon Hunziker hat um 10:25 Uhr schon das Coaching mit Lia.');
    expect(p.text('td.warning')[0]).toContain(
      'Simon Hunziker arbeitet laut Einsatzplan am Montagnachmittag nicht. Trotzdem speichern?',
    );
    await p.click('td.warning.cancel');
    expect([p.calls.length, p.all('td.warning').length]).toEqual([1, 0]);
    await p.click('td.sub.save');
    await p.click('td.warning.anyway');
    expect(p.calls.at(-1)).toEqual(['substitute', 'sport', 'petra', 'simon', '', true]);
    expect(p.all('td.warning')).toEqual([]);
  });

  it('shows a small sign in the cell, and its sentence on a tap', async () => {
    const answer = day();
    const lesson = TeamDuty.fromPartial({
      ...sport,
      open: false,
      substitute: true,
      warnings: [{ name: 'Lukas Meier', startsAt: '10:25', title: 'Besprechung' }],
    });
    answer.people[1]!.cells[1]!.duties = [lesson];
    const p = await show(answer);
    expect(p.text('td.duty')[0]).toContain('Turnen (Stv.)');
    expect(p.all('td.warn')[0]!.title).toBe('Lukas Meier hat um 10:25 Uhr schon: Besprechung.');
    await p.click('td.warn');
    expect(p.text('td.warn.text')).toEqual(['Lukas Meier hat um 10:25 Uhr schon: Besprechung.']);
  });

  it('shows both notes of the day when somebody else was faster, and sends the version the own one began with', async () => {
    const p = await show(day({ note: '', noteVersion: 1n }));
    await p.set('td.dayNote', 'Mein Text');
    await p.live((d) => Object.assign(d, { note: 'Ihr Text', noteVersion: 2n }));
    expect(p.text('td.newer.text')).toEqual(['Ihr Text']);
    expect((p.all('td.dayNote')[0] as HTMLTextAreaElement).value).toBe('Mein Text');
    p.refuse('stale');
    await p.click('td.dayNote.save');
    expect(p.versions).toEqual([1n]);
    expect((p.all('td.dayNote')[0] as HTMLTextAreaElement).value).toBe('Mein Text');
    p.refuse('');
    await p.click('td.newer.keep');
    expect(p.all('td.newer')).toEqual([]);
    await p.click('td.dayNote.save');
    expect(p.versions).toEqual([1n, 2n]);
    // Or the other one is taken over.
    await p.set('td.dayNote', 'Noch einer');
    await p.live((d) => Object.assign(d, { note: 'Neuer', noteVersion: 3n }));
    await p.click('td.newer.take');
    expect((p.all('td.dayNote')[0] as HTMLTextAreaElement).value).toBe('Neuer');
  });

  it('shows both of a person too, her note and where she is not, and sends what each began with', async () => {
    const p = await show(day());
    await p.click('td.edit', 1);
    await p.set('td.note', 'Schlüssel');
    await p.click('td.away.window');
    await p.live((d) => Object.assign(d.people[0]!, { note: 'Beamer', noteVersion: 5n, awaySeen: '' }));
    expect(p.text('td.newer.text')).toEqual(['ist da', 'Beamer']);
    await p.click('td.away.save');
    expect(p.calls).toEqual([['away', 'petra', true, [], '10:25–11:10']]);
    // The note is not saved yet, so the panel stays with it.
    expect((p.all('td.note')[0] as HTMLInputElement).value).toBe('Schlüssel');
    await p.click('td.note.save');
    expect(p.versions).toEqual([0n]);
  });

  it('keeps the person chosen as a substitute when the page reads again', async () => {
    const p = await show();
    await p.set('td.sub', 'simon', 'change');
    await p.live((d) => (d.open = d.open.map((o) => ({ ...o, duty: { ...o.duty! } }))));
    expect((p.all('td.sub')[0] as HTMLSelectElement).value).toBe('simon');
    await p.click('td.sub.save');
    expect(p.calls.at(-1)).toEqual(['substitute', 'sport', 'petra', 'simon', '', false]);
  });

  it('names a personal offering of another circle only «Angebot», and leaves a special day to its own page', async () => {
    const answer = day();
    const hidden = TeamDuty.fromPartial({ ...sport, title: '', unnamed: true, special: true });
    answer.people[0]!.cells[1]!.duties = [hidden];
    answer.open[0]!.duty = hidden;
    const p = await show(answer);
    expect(p.text('td.open.what')).toEqual(['Angebot, 10:25–11:10']);
    expect(p.text('td.special')).toEqual(['Wer hier einspringt, steht beim Spezialtag und wird dort geändert.']);
    expect(p.all('td.sub')).toEqual([]);
  });

  it('gives whoever is no teacher and stands in today the check-in of the lesson, and nobody else', async () => {
    const mine = () => {
      const answer = day({ mayEnter: false });
      answer.people[1]!.cells[1]!.duties = [TeamDuty.fromPartial({ ...sport, open: false, substitute: true })];
      return answer;
    };
    expect((await show(mine(), date, Role.ROLE_CARE_STAFF)).text('mc.name')).toEqual(['Noah S.']);
    TestBed.resetTestingModule();
    expect((await show(mine(), date, Role.ROLE_TEACHER)).all('td.checks')).toEqual([]);
    TestBed.resetTestingModule();
    expect((await show(day({ mayEnter: false }), date, Role.ROLE_CARE_STAFF)).all('td.checks')).toEqual([]);
  });

  it('keeps what was written when somebody else was faster, and says so', async () => {
    const p = await show();
    p.refuse('stale');
    await p.click('td.edit');
    await p.set('td.note', 'Schlüssel');
    await p.click('td.note.save');
    expect(p.text('td.notSaved')).toEqual(['Jemand hat inzwischen etwas geändert. Bitte schau es nochmals an.']);
    expect((p.all('td.note')[0] as HTMLInputElement).value).toBe('Schlüssel');
  });

  it('enters a meeting with the reader in it, and asks for what is missing first', async () => {
    const p = await show(day({ mayEnter: false }));
    await p.click('td.meeting.new');
    await p.click('td.meeting.save');
    expect(p.calls).toEqual([]);
    expect(p.text('td.notSaved')[0]).toContain('Bitte Titel');
    await p.set('td.meeting.title', 'Besprechung');
    await p.set('td.meeting.from', '16:00');
    await p.click('staff.person', 1);
    await p.click('td.meeting.save');
    expect(p.calls).toEqual([['Besprechung', '16:00', ['lukas', 'petra']]]);
  });

  it('gives a colleague only her own row to change, and nobody a day that is over', async () => {
    const p = await show(day({ mayEnter: false }));
    expect(p.all('td.edit').map((b) => b.closest('tr')!.dataset['person'])).toEqual(['lukas']);
    expect([...p.all('td.sub'), ...p.all('td.dayNote')]).toEqual([]);
    TestBed.resetTestingModule();
    const old = await show(day(), { ...date, day: 12 });
    expect([...old.all('td.edit'), ...old.all('td.sub'), ...old.all('td.meetings')]).toEqual([]);
  });

  it('keeps the site when the level is chosen before the page of the site is there', async () => {
    const p = await show(day({ levels: [{ id: 'l1' }, { id: 'l2' }] }));
    for (const [id, value] of [
      ['td.site', 's2'],
      ['td.level', 'l2'],
    ] as const) {
      const field = p.all(id)[0] as HTMLSelectElement;
      field.value = value;
      field.dispatchEvent(new Event('change'));
    }
    await p.live(() => undefined);
    expect(p.asked.at(-1)).toMatchObject({ siteId: 's2', levelId: 'l2' });
  });

  it('lets nobody write on the page of the level before while the one she chose is on its way', async () => {
    const p = await show(day({ levels: [{ id: 'l1' }, { id: 'l2' }] }));
    let arrive = () => undefined as void;
    p.hold(new Promise<void>((done) => (arrive = done)));
    expect(p.all('td.dayNote')).toHaveLength(1);
    expect(p.all('td.edit').length).toBeGreaterThan(0);
    await p.set('td.level', 'l2', 'change');
    expect(p.all('td.dayNote')).toHaveLength(0);
    expect(p.all('td.edit')).toHaveLength(0);
    arrive();
    await p.live(() => undefined);
    expect(p.all('td.dayNote')).toHaveLength(1);
  });

  it('opens on the place chosen last, and on the own one when that is gone', async () => {
    const p = await show();
    await p.set('td.site', 's2', 'change');
    expect(p.asked.at(-1)).toMatchObject({ siteId: 's2', levelId: 'l1' });
    TestBed.resetTestingModule();
    expect((await show()).asked[0]).toMatchObject({ siteId: 's2', levelId: 'l1', date: undefined });
    localStorage.setItem('sk.daysheet.place', 'gone|l1');
    TestBed.resetTestingModule();
    expect((await show()).asked.map((q) => q.siteId)).toEqual(['gone', '']);
  });
});
