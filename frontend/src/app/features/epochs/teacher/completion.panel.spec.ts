import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import {
  CompletionRow,
  CompletionStatus,
  GetCompletionsResponse,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { CompletionApi } from './completion.api';
import { CompletionPanel } from './completion.panel';

// Slice 2F.9: a read that began before a save and answers after it must not take the saved value off the screen.

describe('the tab Abschluss: a stale read', () => {
  it('does not revert a saved status when a read that began before the save answers after it', async () => {
    const row = (status: CompletionStatus): CompletionRow =>
      CompletionRow.fromPartial({ studentId: 's1', name: 'Lara Wenger', status, enrolmentId: 'e1' });
    const respond = (status: CompletionStatus): GetCompletionsResponse =>
      GetCompletionsResponse.fromPartial({ offeringId: 'o1', canRecord: true, rows: [row(status)] });
    const server = { status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED };
    const held: { release?: () => void } = {};
    let hold = false;
    const api = {
      changes: signal(0),
      connects: signal(0),
      get: async () => {
        // The answer carries the state at the time of the call.
        const answer = respond(server.status);
        if (hold) {
          hold = false;
          await new Promise<void>((r) => (held.release = r));
        }
        return answer;
      },
      record: (_o: string, entries: { status: CompletionStatus }[]) => {
        server.status = entries[0].status;
        return Promise.resolve({ completions: respond(server.status), errors: [], saved: 1 });
      },
    };
    TestBed.overrideComponent(CompletionPanel, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(CompletionPanel);
    fixture.componentRef.setInput('offeringId', 'o1');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const select = () =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLSelectElement>('[data-e2e="cmp.select"]')!;
    expect(select().value).toBe(String(CompletionStatus.COMPLETION_STATUS_UNSPECIFIED));

    // A read starts (a live event) and is held; before it answers, the teacher chooses a status and the save finishes.
    hold = true;
    api.changes.update((n) => n + 1);
    await settle();
    select().value = String(CompletionStatus.COMPLETION_STATUS_COMPLETED);
    select().dispatchEvent(new Event('change'));
    await settle();
    expect(select().value).toBe(String(CompletionStatus.COMPLETION_STATUS_COMPLETED));
    held.release!();
    await settle();
    expect(select().value).toBe(String(CompletionStatus.COMPLETION_STATUS_COMPLETED));
  });

  it('keeps every saved row when the answers of saves side by side arrive in another order', async () => {
    const rows = ['s1', 's2'].map((studentId) => CompletionRow.fromPartial({ studentId, name: studentId }));
    const respond = () => GetCompletionsResponse.fromPartial({ offeringId: 'o1', canRecord: true, rows: [...rows] });
    const answers: (() => void)[] = [];
    const api = {
      changes: signal(0),
      connects: signal(0),
      get: () => Promise.resolve(respond()),
      record: async (_o: string, entries: { studentId: string; status: CompletionStatus }[]) => {
        const at = rows.findIndex((r) => r.studentId === entries[0]!.studentId);
        rows[at] = CompletionRow.fromPartial({ ...rows[at]!, status: entries[0]!.status, rowVersion: 1n });
        const completions = respond();
        await new Promise<void>((r) => answers.push(r));
        return { completions, errors: [], saved: 1 };
      },
    };
    TestBed.overrideComponent(CompletionPanel, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(CompletionPanel);
    fixture.componentRef.setInput('offeringId', 'o1');
    const settle = async () => {
      for (let round = 0; round < 10; round++) await fixture.whenStable();
    };
    await settle();
    const el = fixture.nativeElement as HTMLElement;
    const select = (n: number) => el.querySelectorAll<HTMLSelectElement>('[data-e2e="cmp.select"]')[n]!;
    const done = String(CompletionStatus.COMPLETION_STATUS_COMPLETED);
    for (const n of [0, 1]) {
      select(n).value = done;
      select(n).dispatchEvent(new Event('change'));
      await settle();
    }
    // The second save answers with both rows, then the first one, whose answer is from before it.
    answers[1]!();
    await settle();
    answers[0]!();
    await settle();
    expect([select(0).value, select(1).value]).toEqual([done, done]);
    expect(el.querySelector('[data-e2e="cmp.progress"]')!.textContent).toContain('2 von 2');
  });

  it('keeps the row with goals that are being typed whatever is searched for', async () => {
    const rows = ['Lara Wenger', 'Leo Keller'].map((name, i) =>
      CompletionRow.fromPartial({
        studentId: `s${i}`,
        name,
        enrolmentId: `e${i}`,
        goalsOpen: true,
        goals: [{ text: 'A' }],
      }),
    );
    const api = {
      changes: signal(0),
      connects: signal(0),
      get: () => Promise.resolve(GetCompletionsResponse.fromPartial({ offeringId: 'o1', canRecord: true, rows })),
    };
    TestBed.overrideComponent(CompletionPanel, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(CompletionPanel);
    fixture.componentRef.setInput('offeringId', 'o1');
    const el = fixture.nativeElement as HTMLElement;
    const at = <T extends HTMLElement>(id: string) => el.querySelector<T>(`[data-e2e="${id}"]`);
    const names = () => [...el.querySelectorAll('[data-e2e="cmp.name"]')].map((e) => e.textContent);
    const settle = async () => {
      for (let round = 0; round < 6; round++) await fixture.whenStable();
    };
    const type = async (id: string, text: string) => {
      at<HTMLInputElement>(id)!.value = text;
      at(id)!.dispatchEvent(new Event('input'));
      await settle();
    };
    await settle();
    at('cmp.sheet')!.click();
    await settle();
    at('cmp.goals.edit')!.click();
    await settle();
    await type('ge.input', 'Ein eigenes Ziel');
    await type('search', 'keller');
    expect(names()).toEqual(['Lara Wenger', 'Leo Keller']);
    expect(at<HTMLInputElement>('ge.input')!.value).toBe('Ein eigenes Ziel');
    expect(at('search.found')!.textContent).toBe('1 von 2');
    at('ge.cancel')!.click();
    await settle();
    expect(names()).toEqual(['Leo Keller']);
  });

  /** Two teachers of one offering: a server with one sheet, which refuses an entry that is based on another version. */
  async function twoTeachers() {
    const s = {
      row: CompletionRow.fromPartial({ studentId: 's1', name: 'Lara Wenger', enrolmentId: 'e1' }),
      lose: false,
      offline: false,
      sends: 0,
      changes: signal(0),
      connects: signal(0),
    };
    const respond = () => GetCompletionsResponse.fromPartial({ offeringId: 'o1', canRecord: true, rows: [s.row] });
    const save = (status: CompletionStatus, comment: string, by: string) =>
      (s.row = CompletionRow.fromPartial({
        ...s.row,
        status,
        comment,
        recordedByName: by,
        rowVersion: s.row.rowVersion + 1n,
      }));
    const api = {
      changes: s.changes,
      connects: s.connects,
      get: () => Promise.resolve(respond()),
      record: (_o: string, entries: { status: CompletionStatus; comment: string; rowVersion?: bigint }[]) => {
        s.sends++;
        if (s.offline) return Promise.reject(new Error('connection closed'));
        const e = entries[0]!;
        const stale = e.rowVersion !== s.row.rowVersion;
        if (!stale) save(e.status, e.comment, 'Ruth Ammann');
        if (s.lose) return Promise.reject(new Error('connection closed'));
        const errors = stale ? [{ studentId: 's1', field: 'sheet', code: 'stale', index: 0 }] : [];
        return Promise.resolve({ completions: respond(), errors, saved: stale ? 0 : 1 });
      },
    };
    TestBed.overrideComponent(CompletionPanel, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(CompletionPanel);
    fixture.componentRef.setInput('offeringId', 'o1');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const at = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="cmp.${id}"]`);
    const choose = async (status: CompletionStatus) => {
      const select = at('select') as HTMLSelectElement;
      select.value = String(status);
      select.dispatchEvent(new Event('change'));
      await settle();
    };
    return { s, save, at, choose, settle };
  }
  const { COMPLETION_STATUS_COMPLETED: DONE, COMPLETION_STATUS_NOT_COMPLETED: NOT } = CompletionStatus;
  const REMOVAL = CompletionStatus.COMPLETION_STATUS_REMOVAL_REQUESTED;

  it('takes a status back at once, asks before more than a status goes, and keeps the sheet when she says so', async () => {
    const t = await twoTeachers();
    const OPEN = CompletionStatus.COMPLETION_STATUS_UNSPECIFIED;
    await t.choose(DONE);
    await t.choose(OPEN);
    expect(t.at('clear')).toBeNull();
    expect(t.s.row.status).toBe(OPEN);
    expect(t.at('state')!.textContent).toContain('Offen');

    t.save(NOT, 'Drei Aufträge fehlen.', 'Ruth Ammann');
    t.s.changes.set(1);
    await t.settle();
    const sends = t.s.sends;
    await t.choose(OPEN);
    expect(t.at('clear')).not.toBeNull();
    expect(t.s.sends).toBe(sends);
    t.at('clear.keep')!.click();
    await t.settle();
    expect(t.s.row).toMatchObject({ status: NOT, comment: 'Drei Aufträge fehlen.' });
    await t.choose(OPEN);
    t.at('clear.yes')!.click();
    await t.settle();
    expect(t.s.row).toMatchObject({ status: OPEN, comment: '' });
    expect(t.at('state')!.textContent).toContain('Offen');
  });

  it('keeps what could not be saved yet, its status and its comment, when she keeps the sheet', async () => {
    const t = await twoTeachers();
    const OPEN = CompletionStatus.COMPLETION_STATUS_UNSPECIFIED;
    const comment = async (text: string) => {
      if (!t.at('sheet.body')) t.at('sheet')!.click();
      await t.settle();
      const field = t.at('comment') as HTMLTextAreaElement;
      field.value = text;
      field.dispatchEvent(new Event('change'));
      await t.settle();
    };
    t.s.offline = true;
    await t.choose(NOT);
    await comment('Zwei Aufträge fehlen.');
    await t.choose(OPEN);
    t.at('clear.keep')!.click();
    await t.settle();
    expect((t.at('select') as HTMLSelectElement).value).toBe(String(NOT));
    t.s.offline = false;
    t.s.connects.set(1);
    await t.settle();
    expect(t.s.row).toMatchObject({ status: NOT, comment: 'Zwei Aufträge fehlen.' });

    // A saved sheet whose new status is not saved yet keeps the new one.
    t.s.offline = true;
    await t.choose(DONE);
    await t.choose(OPEN);
    t.at('clear.keep')!.click();
    await t.settle();
    t.s.offline = false;
    t.s.connects.set(2);
    await t.settle();
    expect(t.s.row).toMatchObject({ status: DONE, comment: 'Zwei Aufträge fehlen.' });
  });

  it('names nobody when the sheet was taken back meanwhile', async () => {
    const t = await twoTeachers();
    t.save(NOT, 'Drei Aufträge fehlen.', 'Ruth Ammann');
    t.s.changes.set(1);
    await t.settle();
    t.save(CompletionStatus.COMPLETION_STATUS_UNSPECIFIED, '', '');
    await t.choose(DONE);
    expect(t.at('stale')!.textContent).toContain('Inzwischen wurde dieses Blatt geändert.');
  });

  it('does not overwrite a sheet that another teacher saved while a row waits, and lets the person choose', async () => {
    const t = await twoTeachers();
    // *Bitte abmelden* waits for its comment; meanwhile Daniel Ryser saves the sheet, and it arrives live.
    await t.choose(REMOVAL);
    t.save(DONE, 'sicher', 'Daniel Ryser');
    t.s.changes.set(1);
    await t.settle();
    await t.choose(NOT);
    expect(t.s.row).toMatchObject({ status: DONE, comment: 'sicher' });
    expect(t.at('stale')!.textContent).toContain('Inzwischen hat Daniel Ryser dieses Blatt geändert');
    expect((t.at('select') as HTMLSelectElement).value).toBe(String(NOT));
    t.at('stale.keep')!.click();
    await t.settle();
    expect(t.s.row).toMatchObject({ status: NOT, recordedByName: 'Ruth Ammann' });
    expect(t.at('stale')).toBeNull();
    expect(t.at('row.saved')).not.toBeNull();
  });

  it('takes the saved sheet instead', async () => {
    const t = await twoTeachers();
    await t.choose(REMOVAL);
    t.save(DONE, 'sicher', 'Daniel Ryser');
    await t.choose(NOT);
    t.at('stale.take')!.click();
    await t.settle();
    expect((t.at('select') as HTMLSelectElement).value).toBe(String(DONE));
    expect(t.at('stale')).toBeNull();
    await t.choose(NOT);
    expect(t.s.row.status).toBe(NOT);
  });

  it('goes on from the own save when only its answer was lost', async () => {
    const t = await twoTeachers();
    t.s.lose = true;
    await t.choose(DONE);
    t.s.lose = false;
    await t.choose(NOT);
    expect(t.at('stale')).toBeNull();
    expect(t.s.row).toMatchObject({ status: NOT, rowVersion: 2n });
  });

  it('says that a status is not saved while the connection is away, also after a load, and sends it once when it is back', async () => {
    const t = await twoTeachers();
    t.s.offline = true;
    await t.choose(DONE);
    expect(t.at('row.unsaved')!.textContent).toContain('noch nicht gespeichert');
    t.s.changes.set(1);
    await t.settle();
    expect(t.at('row.unsaved')).not.toBeNull();
    expect(t.at('state')!.textContent).toContain('Offen');
    t.s.offline = false;
    t.s.connects.set(1);
    await t.settle();
    expect(t.s.row.status).toBe(DONE);
    expect(t.at('row.unsaved')).toBeNull();
    expect(t.at('row.saved')).not.toBeNull();
    const sends = t.s.sends;
    t.s.connects.set(2);
    await t.settle();
    expect(t.s.sends).toBe(sends);
  });
});
