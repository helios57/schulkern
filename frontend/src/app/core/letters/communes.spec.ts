import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { vi } from 'vitest';
import {
  Commune,
  Confirmation,
  ConfirmationKind,
  GetStudentCommuneResponse,
  ListCommunesResponse,
  ListConfirmationsResponse,
} from '../../../gen/schulkern/core/v1/communes';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { letterChange } from '../people/letter-audit';
import { OfficeTodos } from '../people/office-todos';
import { peopleDictionary } from '../people/people.i18n';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { CommuneCard } from './commune-card';
import { CommunesApi, communeProblem } from './communes.api';
import { communesDictionary } from './communes.i18n';
import { CommunesPage } from './communes.page';
import { ConfirmationsPage } from './confirmations.page';
import { ConfirmationsRow } from './confirmations.row';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));

/** Renders a page or a card against the answers in api. */
async function render<T>(component: Type<T>, api: Record<string, unknown>, role = Role.ROLE_SECRETARY) {
  const changed = signal(0);
  const provider = { provide: CommunesApi, useValue: { changed, ...api } };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      provider,
      { provide: SessionStore, useValue: { view: () => role, me: () => null, features: () => [] } },
    ],
  });
  for (const card of [CommuneCard, ConfirmationsRow])
    TestBed.overrideComponent(card as Type<unknown>, { set: { providers: [provider] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('communes', communesDictionary);
  await i18n.register('settings', settingsDictionary);
  await i18n.register('people', peopleDictionary);
  const fixture = TestBed.createComponent(component);
  if (component === (CommuneCard as unknown)) fixture.componentRef.setInput('studentId', 'timo');
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const field =
    (event: string) =>
    async (id: string, text: string, i = 0) => {
      const input = all(id)[i] as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event(event));
      await settle();
    };
  return {
    i18n,
    changed,
    settle,
    all,
    page: fixture.componentInstance,
    text: (id: string) => all(id).map((e) => e.textContent?.replace(/\s+/g, ' ').trim() ?? ''),
    click: async (id: string, i = 0) => {
      all(id)[i]!.click();
      await settle();
    },
    type: field('input'),
    choose: field('change'),
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

const talwil = Commune.fromPartial({
  id: 'c1',
  name: 'Gemeinde Talwil',
  email: 'a@b.example.ch',
  children: 2,
  version: 3n,
});
const communes = (more: object = {}) =>
  ListCommunesResponse.fromPartial({
    communes: [talwil],
    rules: { schoolTemplateId: 't1', exitTemplateId: 't2' },
    version: 7n,
    templates: [
      { id: 't1', name: 'Schulbestätigung', fitsSchool: true },
      { id: 't2', name: 'Austrittsbestätigung', fitsExit: true },
      { id: 't3', name: 'Mit Klasse' },
    ],
    lastGrade: 11,
    ...more,
  });

describe('Schulgemeinden', () => {
  it('keeps what was typed when a save is refused, and sends no address where there is none', async () => {
    const saves: [string, Commune][] = [];
    let answer = () => refused(GrpcStatus.ALREADY_EXISTS, 'name') as Promise<void>;
    const p = await render(CommunesPage, {
      communes: () => Promise.resolve(communes()),
      save: (key: string, c: Commune) => (saves.push([key, c]), answer()),
    });
    expect(p.text('communes.children')).toEqual(['2 Kinder']);
    // The day is the leadership's alone.
    expect(p.all('communes.month')).toHaveLength(0);
    await p.click('communes.add');
    expect(p.page.mayLeave()).toBe(true);
    await p.type('communes.name', ' Gemeinde Bergwil ');
    expect(p.page.mayLeave()).not.toBe(true);
    await p.click('communes.save');
    expect(p.text('communes.failed')[0]).toContain('mit diesem Namen gibt es schon');
    await p.type('communes.town', 'Bergwil');
    answer = () => refused(GrpcStatus.ABORTED, 'stale') as Promise<void>;
    await p.click('communes.save');
    expect(p.all('communes.failed.reload')).toHaveLength(1);
    answer = () => Promise.resolve();
    await p.click('communes.save');
    expect(saves[0]![1]).toMatchObject({ name: 'Gemeinde Bergwil', address: undefined });
    expect(saves[2]![1].address).toMatchObject({ town: 'Bergwil', countryCode: 'CH' });
    // The same content goes with the same key.
    expect(saves[1]![0]).toBe(saves[2]![0]);
    expect(saves[0]![0]).not.toBe(saves[1]![0]);
    expect(p.all('communes.form')).toHaveLength(0);
  });

  it('asks again with the new number when children came meanwhile', async () => {
    const agreed: number[] = [];
    let left = 3;
    const p = await render(CommunesPage, {
      communes: () => Promise.resolve(communes()),
      remove: (_: string, __: Commune, n: number) => (agreed.push(n), Promise.resolve(n === left ? 0 : left)),
    });
    await p.click('communes.remove');
    expect(p.text('communes.remove.ask')[0]).toContain('2 Kinder gehören');
    await p.click('communes.remove.yes');
    expect(p.text('communes.remove.ask')[0]).toContain('3 Kinder gehören');
    left = 3;
    await p.click('communes.remove.yes');
    expect(agreed).toEqual([2, 3]);
    expect(p.text('communes.saved')[0]).toContain('entfernt');
  });

  it('lets the leadership set the day, with the templates that fit', async () => {
    const saves: unknown[] = [];
    let answer = () => refused(GrpcStatus.FAILED_PRECONDITION, 'placeholder:Klasse') as Promise<void>;
    const p = await render(
      CommunesPage,
      {
        communes: () => Promise.resolve(communes()),
        saveRules: (_: string, rules: object, version: bigint) => (saves.push([{ ...rules }, version]), answer()),
      },
      Role.ROLE_SCHOOL_ADMIN,
    );
    expect(p.all('communes.day')).toHaveLength(0);
    await p.choose('communes.month', '9');
    expect((p.all('communes.day')[0] as HTMLSelectElement).value).toBe('1');
    expect(p.text('communes.template.school')[0]).not.toContain('Mit Klasse');
    expect(p.text('communes.lastGrade')[0]).toContain('(11)');
    await p.click('communes.rules.save');
    expect(p.text('communes.rules.failed')[0]).toContain('{Klasse}');
    answer = () => Promise.resolve();
    await p.choose('communes.month', '0');
    await p.click('communes.rules.save');
    expect(saves[1]).toEqual([expect.objectContaining({ month: 0, day: 0, schoolTemplateId: 't1' }), 7n]);
    expect(p.text('communes.rules.saved')[0]).toContain('Gespeichert.');
  });
});

const child = (studentId: string, more: object = {}) =>
  Confirmation.fromPartial({
    studentId,
    childName: studentId,
    kind: ConfirmationKind.CONFIRMATION_KIND_SCHOOL,
    yearId: 'y1',
    yearName: '2026/27',
    birthDate: { year: 2017, month: 5, day: 9 },
    fingerprint: 'f',
    ...more,
  });
const exit = {
  kind: ConfirmationKind.CONFIRMATION_KIND_EXIT,
  lastDay: { year: 2027, month: 7, day: 2 },
  communeName: 'Gemeinde Talwil',
};
const SENT = new Date('2027-01-13T08:00:00Z');
const overview = (more: object = {}) =>
  ListConfirmationsResponse.fromPartial({
    on: true,
    communes: [
      { due: [child('Timo Brunner'), child('Mia Roth', { ...exit, communeName: '' })] },
      {
        communeId: 'c1',
        name: 'Gemeinde Talwil',
        due: [
          child('Leo Keller'),
          child('Anna Nussbaum', { birthDate: undefined }),
          child('Lea Pfister', { own: true }),
          child('Nils Jost', { ...exit }),
        ],
        sendings: [
          {
            id: 's1',
            letters: 2,
            missing: 1,
            confirmations: [
              child('Zoe Hug'),
              child('Mia Roth', { sentAt: SENT, sentBy: 'Karin Tobler' }),
              child('Lea Pfister', { own: true }),
              child('Nils Jost', { outdated: true }),
            ],
          },
          { id: 's2', letters: 1, confirmations: [child('Max Lauber', { sentAt: SENT })] },
          { id: 's3', missing: 2, confirmations: [child('Lea Pfister', { own: true })] },
          { id: 's4', confirmations: [child('Max Lauber', { outdated: true })] },
        ],
      },
    ],
    discarded: [child('Ella Mathys')],
    ...more,
  });

describe('Bestätigungen für die Gemeinden', () => {
  it('finishes only what is complete and may be done by the reader, and what the search left', async () => {
    const did: unknown[] = [];
    const p = await render(ConfirmationsPage, {
      confirmations: () => Promise.resolve(overview()),
      communes: () => Promise.resolve(communes()),
      finish: (_: string, id: string, items: Confirmation[]) => (
        did.push([id, items.map((c) => c.studentId)]),
        Promise.resolve()
      ),
      set: (_: string, ...rest: unknown[]) => (did.push(rest), Promise.resolve()),
      settle: (_: string, c: Confirmation, restore: boolean) => (did.push([c.studentId, restore]), Promise.resolve()),
      markSent: (_: string, id: string, c?: Confirmation) => (did.push([id, c?.studentId]), Promise.resolve()),
      open: () => refused(GrpcStatus.FAILED_PRECONDITION, 'incomplete'),
    });
    expect(p.text('confirmations.commune.name')).toEqual(['Ohne Schulgemeinde', 'Gemeinde Talwil']);
    expect(p.text('confirmations.noMail')[0]).toContain('schickt den Gemeinden noch keine E-Mails');
    expect(p.text('confirmations.state')).toEqual([
      '1 von 3 verschickt',
      'Verschickt',
      'Geprüft, noch nicht verschickt',
      'Gilt nicht mehr',
    ]);
    // What is not in the file is said, and without a letter there is none to load.
    expect(p.text('confirmations.missing').map((t) => t.split(' PDF')[0])).toEqual([
      '1 Brief ist nicht im',
      '2 Briefe sind nicht im',
    ]);
    expect(p.all('confirmations.download')).toHaveLength(2);
    expect(p.text('confirmations.outdated')).toHaveLength(2);
    expect(p.text('confirmations.sent')[0]).toContain('09:00, festgehalten von Karin Tobler');
    expect(p.text('confirmations.finish')).toEqual(['1 Bestätigung abschliessen: Gemeinde Talwil']);
    expect(p.text('confirmations.hint.text')).toEqual([
      'Austrittsbestätigung für Mia Roth: Die Schulgemeinde fehlt.',
      'Austrittsbestätigung für Nils Jost an die Gemeinde Talwil schicken?',
    ]);
    await p.click('confirmations.finish');
    await p.click('confirmations.finishOne');
    expect((p.all('confirmations.assign')[1] as HTMLButtonElement).disabled).toBe(true);
    await p.choose('confirmations.pick', 'c1', 1);
    await p.click('confirmations.assign', 1);
    expect(p.text('confirmations.done')[0]).toContain('Timo Brunner gehört jetzt zu: Gemeinde Talwil.');
    await p.click('confirmations.discard');
    expect(p.all('confirmations.markSent')).toHaveLength(1);
    await p.click('confirmations.markSent');
    await p.click('confirmations.markSentOne');
    // Only what is true, not out and not about the reader's own child is noted; what is out cannot be taken back, and what is not true any more is taken away.
    expect(p.all('confirmations.markSentOne')).toHaveLength(1);
    expect(p.text('confirmations.restore')).toEqual(['Zurücknehmen', 'Entfernen', 'Entfernen', 'Zurücknehmen']);
    await p.click('confirmations.restore', 1);
    expect(p.text('confirmations.done')[0]).toContain('Die alte Bestätigung für Nils Jost ist entfernt.');
    await p.click('confirmations.restore', 3);
    expect(did).toEqual([
      ['c1', ['Leo Keller']],
      ['c1', ['Nils Jost']],
      ['Timo Brunner', 'c1', ''],
      ['Mia Roth', false],
      ['s1', undefined],
      ['s1', 'Zoe Hug'],
      ['Nils Jost', true],
      ['Ella Mathys', true],
    ]);
    await p.click('confirmations.download');
    expect(p.text('confirmations.failed')[0]).toContain('keinen Brief mehr, der gilt');
    (p.page as unknown as { search: { text: { set(t: string): void } } }).search.text.set('jost');
    await p.settle();
    expect(p.all('confirmations.finish')).toHaveLength(0);
    expect(p.all('confirmations.hint')).toHaveLength(1);
  });

  it('says that the school sends nothing, and that a page did not load', async () => {
    let load = () => Promise.resolve(ListConfirmationsResponse.fromPartial({}));
    const p = await render(ConfirmationsPage, {
      confirmations: () => load(),
      communes: () => Promise.resolve(communes()),
    });
    expect(p.text('confirmations.off')[0]).toContain('keine Bestätigungen');
    expect(p.all('confirmations.noMail')).toHaveLength(0);
    load = () => refused(GrpcStatus.UNAVAILABLE, 'x') as never;
    p.changed.set(1);
    await p.settle();
    expect(p.all('confirmations.unloaded')).toHaveLength(1);
  });
});

describe('Der Hinweis in der Übersicht', () => {
  it('asks about one child by name, counts more of them, and is gone with the last one', async () => {
    const only = (due: Confirmation[]) =>
      ListConfirmationsResponse.fromPartial({
        on: true,
        communes: [{ communeId: 'c1', name: 'Gemeinde Talwil', due }],
      });
    let answer = only([child('Nils Jost', { ...exit }), child('Lea Pfister', { own: true, entry: true })]);
    const p = await render(ConfirmationsRow, { confirmations: () => Promise.resolve(answer) });
    const hints = () => p.text('people.dashboard.confirmations.hint');
    await vi.waitFor(() =>
      expect(hints()).toEqual(['Austrittsbestätigung für Nils Jost an die Gemeinde Talwil schicken?']),
    );
    expect(TestBed.inject(OfficeTodos).any()).toBe(true);
    answer = overview();
    p.changed.set(1);
    await p.settle();
    expect(hints()).toEqual(['Eintritte und Austritte: 2 Bestätigungen für die Gemeinden prüfen']);
    expect(p.text('people.dashboard.confirmations.due')).toEqual([
      '3 Schulbestätigungen für die Gemeinden sind bereit zum Prüfen',
    ]);
    answer = only([]);
    p.changed.set(2);
    await p.settle();
    expect(hints()).toEqual([]);
    expect(TestBed.inject(OfficeTodos).any()).toBe(false);
  });
});

describe('Die Schulgemeinde eines Kindes', () => {
  it('is set by the office, and a refusal shows what holds now', async () => {
    const sets: unknown[] = [];
    let now = GetStudentCommuneResponse.fromPartial({ communes: [talwil, { id: 'c2', name: 'Gemeinde Bergwil' }] });
    let answer = () => refused(GrpcStatus.ABORTED, 'stale') as Promise<void>;
    const p = await render(CommuneCard, {
      of: () => Promise.resolve(now),
      set: (_: string, ...rest: string[]) => (sets.push(rest), answer()),
    });
    await vi.waitFor(() => expect(p.text('communeCard.name')).toEqual(['Keine Schulgemeinde']));
    await p.click('communeCard.edit');
    await p.choose('communeCard.pick', 'c1');
    now = GetStudentCommuneResponse.fromPartial({ ...now, communeId: 'c2', name: 'Gemeinde Bergwil' });
    await p.click('communeCard.save');
    expect(p.text('communeCard.failed')[0]).toContain('Inzwischen hat sich etwas geändert.');
    answer = () => Promise.resolve();
    await p.click('communeCard.save');
    expect(sets).toEqual([
      ['timo', 'c1', ''],
      ['timo', 'c1', 'c2'],
    ]);
    expect(p.all('communeCard.pick')).toHaveLength(0);
  });

  it('has no card where the school keeps no communes, and none for anybody else', async () => {
    const read = vi.fn(() => Promise.resolve(GetStudentCommuneResponse.fromPartial({})));
    const p = await render(CommuneCard, { of: read });
    await vi.waitFor(() => expect(read).toHaveBeenCalledTimes(1));
    expect(p.all('communeCard')).toHaveLength(0);
    TestBed.resetTestingModule();
    await render(CommuneCard, { of: read }, Role.ROLE_TEACHER);
    expect(read).toHaveBeenCalledTimes(1);
  });
});

describe('CommunesApi', () => {
  it('sends every call to its method and puts the pieces of a PDF together', async () => {
    const asked: [string, object][] = [];
    const pieces = [
      { file: { data: new Uint8Array([1, 2]), fileName: 'a.pdf' } },
      { file: { data: new Uint8Array([3]) } },
    ];
    const request = (_: unknown, method: { name: string }, input: object) => {
      asked.push([method.name, input]);
      return method.name === 'OpenConfirmations' ? of(...pieces) : of({ children: 2 });
    };
    TestBed.configureTestingModule({
      providers: [CommunesApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    const api = TestBed.inject(CommunesApi);
    const item = child('Leo Keller');
    expect(await api.remove('k', talwil, 1)).toBe(2);
    await Promise.all([
      api.finish('k', 'c1', [item]),
      api.communes(),
      api.confirmations(),
      api.of('s'),
      api.save('k', talwil),
      api.settle('k', item, true),
    ]);
    await Promise.all([
      api.set('k', 's', 'c1', ''),
      api.markSent('k', 's1', item),
      api.saveRules('k', {} as never, 1n),
    ]);
    const file = await api.open({ $case: 'sendingId', sendingId: 's1' });
    expect([file.fileName, [...file.data]]).toEqual(['a.pdf', [1, 2, 3]]);
    expect(asked).toContainEqual([
      'RemoveCommune',
      { idempotencyKey: 'k', id: 'c1', version: 3n, confirmedChildren: 1 },
    ]);
    expect(asked).toContainEqual(['MarkConfirmationsSent', { idempotencyKey: 'k', sendingId: 's1', item }]);
    expect(asked).toHaveLength(11);
  });

  it('has a sentence for what went wrong', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('communes', communesDictionary);
    await i18n.register('people', peopleDictionary);
    const say = (code: GrpcStatus, message: string) => communeProblem(i18n, new GrpcError(code, message));
    expect(say(GrpcStatus.PERMISSION_DENIED, 'student')).toContain('das eigene Kind');
    expect(say(GrpcStatus.FAILED_PRECONDITION, 'out')).toContain('schon verschickt');
    expect(say(GrpcStatus.INTERNAL, 'x')).toContain('nicht geklappt');
    expect(communeProblem(i18n, new Error('offline'))).toContain('nicht geklappt');
    const entry = { action: 'COMMUNES_CHANGED', field: 'confirmation_sent', before: '', after: 'Gemeinde Talwil' };
    expect(letterChange(i18n, entry)).toBe('Bestätigung verschickt: Gemeinde Talwil');
  });
});
