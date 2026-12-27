import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { EMPTY, Subject, of } from 'rxjs';
import { vi } from 'vitest';
import {
  GetLetterDraftRequest,
  GetLetterDraftResponse,
  GetLetterSettingsResponse,
  GetOwnSignatureResponse,
  Letter,
  ListTrialChildrenResponse,
} from '../../../gen/schulkern/core/v1/letters';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { letterChange } from '../people/letter-audit';
import { peopleDictionary } from '../people/people.i18n';
import { EventStream } from '../rpc/events';
import { Leave } from '../leave';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { ChildLettersPage } from './child-letters.page';
import { LettersApi } from './letters.api';
import { LettersCard } from './letters-card';
import { lettersDictionary } from './letters.i18n';
import { MyLettersPage } from './my-letters.page';
import { LetterSettingsPage } from './settings.page';
import { SignatureCard } from './signature-card';
import { shown } from './signature-file';
import { addressLine, injectTrial } from './trial-prefill';
import { TrialChildrenPage } from './trial-children.page';
import { WriteLetterPage } from './write.page';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** Renders a page against the answers in api; `trial`: the child of the address only comes for a trial. */
async function render<T>(component: Type<T>, api: Record<string, unknown>, trial = false, role = Role.ROLE_SECRETARY) {
  const changed = signal(0);
  const useValue = { changed, ...api };
  const route = {
    data: { trial },
    paramMap: convertToParamMap({ id: 'lina' }),
    queryParamMap: convertToParamMap({}),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      Leave,
      { provide: LettersApi, useValue },
      { provide: ActivatedRoute, useValue: { snapshot: route, paramMap: of(route.paramMap) } },
      { provide: SessionStore, useValue: { view: () => role, me: () => null, features: () => [] } },
    ],
  });
  TestBed.overrideComponent(LettersCard, { set: { providers: [{ provide: LettersApi, useValue }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('letters', lettersDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('settings', settingsDictionary);
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(component);
  if (component === (LettersCard as unknown)) fixture.componentRef.setInput('studentId', 'lina');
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
    navigate,
    page: fixture.componentInstance,
    text: (id: string) => all(id).map((e) => e.textContent?.replace(/\s+/g, ' ').trim() ?? ''),
    value: (id: string) => (all(id)[0] as HTMLInputElement).value,
    click: async (id: string, i = 0) => {
      all(id)[i]!.click();
      await settle();
    },
    type: field('input'),
    choose: field('change'),
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

const lina = {
  id: 'lina',
  firstName: 'Lina',
  lastName: 'Baumann',
  siteId: 's1',
  firstDay: day(2027, 3, 3),
  lastDay: day(2027, 3, 5),
  deletedOn: day(2027, 9, 6),
  version: 4n,
  letters: 2,
};
const trials = (more: object = {}) =>
  ListTrialChildrenResponse.fromPartial({ children: [lina], sites: [{ id: 's1', name: 'Spielhausen' }], ...more });

describe('Schnupperkinder', () => {
  it('adds a child, says what is wrong and keeps what was typed', async () => {
    const saves: [string, { firstName: string; lastDay: unknown; siteId: string }][] = [];
    let answer = () => refused(GrpcStatus.INVALID_ARGUMENT, 'address') as Promise<void>;
    const p = await render(TrialChildrenPage, {
      trialChildren: () => Promise.resolve(trials()),
      saveTrialChild: (key: string, child: never) => (saves.push([key, child]), answer()),
    });
    expect(p.text('letters.trial.days')).toEqual(['03.03.2027 – 05.03.2027 · Spielhausen']);
    expect(p.text('letters.trial.until')).toEqual(['Ohne Aufnahme gelöscht am 06.09.2027']);
    expect(p.text('letters.trial.letters')).toEqual(['Briefe (2): Lina']);
    expect(p.all('letters.trial.enrolNext')).toHaveLength(0);
    await p.click('letters.trial.add');
    expect(p.value('letters.trial.site')).toBe('s1');
    await p.click('letters.trial.save');
    expect(p.text('letters.trial.failed')[0]).toContain('ersten Schnuppertag');
    await p.type('letters.trial.firstName', 'Noel');
    await p.type('letters.trial.firstDay', '8.3.2027');
    await p.type('letters.trial.town', 'Lernwil');
    await p.click('letters.trial.save');
    expect(p.text('letters.trial.failed')[0]).toContain('Bitte prüfe die Adresse');
    expect(p.value('letters.trial.firstName')).toBe('Noel');
    answer = () => Promise.resolve();
    await p.click('letters.trial.save');
    // The same content goes with the same key; one day needs no second one.
    expect(saves).toHaveLength(2);
    expect(saves[0]![0]).toBe(saves[1]![0]);
    expect(saves[1]![1]).toMatchObject({ firstName: 'Noel', lastDay: day(2027, 3, 8), siteId: 's1' });
    expect(p.text('letters.trial.saved')[0]).toContain('Gespeichert.');
    expect(p.all('letters.trial.form')).toHaveLength(0);
  });

  it('asks before typed text is lost and opens a child again on the new state', async () => {
    const p = await render(
      TrialChildrenPage,
      {
        trialChildren: () => Promise.resolve(trials({ nextYear: true })),
        saveTrialChild: () => refused(GrpcStatus.ABORTED, 'stale'),
      },
      false,
      Role.ROLE_SCHOOL_ADMIN,
    );
    expect(p.all('letters.trial.enrolNext')).toHaveLength(1);
    expect(p.all('letters.toSettings')).toHaveLength(1);
    await p.click('letters.trial.edit');
    expect(p.page.mayLeave()).toBe(true);
    await p.type('letters.trial.lastDay', '');
    expect(p.page.mayLeave()).not.toBe(true);
    await p.click('letters.trial.save');
    expect(p.text('letters.trial.failed')[0]).toContain('jemand anderes');
    await p.click('letters.trial.failed.reload');
    expect(p.value('letters.trial.lastDay')).toBe('05.03.2027');
    await p.click('letters.trial.cancel');
    expect(p.all('letters.trial.form')).toHaveLength(0);
  });

  it('deletes only after asking, and says when a list does not load', async () => {
    const removed: string[] = [];
    let load = () => Promise.resolve(trials());
    let remove = () => Promise.resolve();
    const p = await render(TrialChildrenPage, {
      trialChildren: () => load(),
      removeTrialChild: (_: string, c: { id: string }) => (removed.push(c.id), remove()),
    });
    await p.click('letters.trial.remove');
    expect(p.text('letters.trial.remove.ask')).toEqual(['Lina mit allen Briefen löschen?']);
    expect(removed).toEqual([]);
    await p.click('letters.trial.remove.yes');
    expect(removed).toEqual(['lina']);
    // Somebody changed her meanwhile: the list shows what she is now.
    remove = () => refused(GrpcStatus.ABORTED, 'stale') as never;
    load = () => Promise.resolve(trials({ children: [{ ...lina, firstName: 'Linda' }] }));
    await p.click('letters.trial.remove');
    await p.click('letters.trial.remove.yes');
    expect(p.text('letters.trial.failed')[0]).toContain('jemand anderes');
    expect(p.text('letters.trial.letters')).toEqual(['Briefe (2): Linda']);
    load = () => refused(GrpcStatus.UNAVAILABLE, 'x') as never;
    p.changed.set(1);
    await p.settle();
    expect(p.all('letters.unloaded')).toHaveLength(1);
  });
});

const letter = (more: object = {}) =>
  Letter.fromPartial({
    id: 'l1',
    title: 'Schnupperbestätigung',
    addressedTo: 'Sandra Baumann',
    datedOn: day(2027, 1, 11),
    writtenBy: 'Andrea Brunner',
    writtenAt: new Date('2027-01-11T08:00:00+01:00'),
    ...more,
  });

describe('Briefe eines Kindes', () => {
  it('shows who has it, sends, deletes and says what did not go', async () => {
    let letters = [
      letter({
        maySend: true,
        recipients: [{ name: 'Mirjam Keller' }, { name: 'Jan Keller', byPost: true }],
      }),
      letter({ id: 'l2', recipients: [{ name: 'Mirjam Keller', sentAt: new Date('2027-01-11T09:00:00+01:00') }] }),
    ];
    const did: string[] = [];
    let send = () => refused(GrpcStatus.FAILED_PRECONDITION, 'by_post') as unknown as Promise<number>;
    const p = await render(ChildLettersPage, {
      of: () => Promise.resolve({ childName: 'Leo Keller', letters }),
      send: () => send(),
      remove: (_: string, id: string) => (did.push(id), Promise.resolve()),
      open: () => refused(GrpcStatus.FAILED_PRECONDITION, 'unreadable'),
    });
    expect(p.text('letters.recipient')).toEqual([
      'Mirjam KellerNoch nicht gesendet',
      'Jan KellerNur per Post',
      'Mirjam KellerGesendet 11.01.2027, 09:00',
    ]);
    expect(p.all('letters.send')).toHaveLength(1);
    await p.click('letters.send');
    expect(p.text('letters.failed')[0]).toContain('Niemand in diesem Haushalt');
    send = () => Promise.resolve(1);
    await p.click('letters.send');
    expect(p.text('letters.done')[0]).toContain('Gesendet an 1 Person.');
    await p.click('letters.open');
    expect(p.text('letters.failed')[0]).toContain('lässt sich nicht öffnen');
    letters = [];
    await p.click('letters.remove', 1);
    await p.click('letters.remove.yes');
    expect(did).toEqual(['l2']);
    expect(p.all('letters.none')).toHaveLength(1);
  });

  it('shows a trial letter as one for the post, and nothing of a child it may not read', async () => {
    let of_ = () => Promise.resolve({ childName: 'Lina Baumann', letters: [letter()] });
    const asked: unknown[] = [];
    const p = await render(ChildLettersPage, { of: (a: unknown) => (asked.push(a), of_()) }, true);
    expect(asked).toEqual([{ studentId: '', trialChildId: 'lina' }]);
    expect(p.text('letters.recipient')).toEqual(['Nur per Post']);
    of_ = () => refused(GrpcStatus.PERMISSION_DENIED, 'student') as never;
    p.changed.set(1);
    await p.settle();
    expect(p.all('letters.letter')).toHaveLength(0);
    expect(p.text('letters.unloaded')).toEqual([
      'Über das eigene Kind schreibt jemand anderes aus dem Sekretariat oder der Schulleitung.',
    ]);
  });

  it('has a card for the office only', async () => {
    const read = vi.fn(() => Promise.resolve({ childName: 'Leo Keller', letters: [letter()] }));
    const p = await render(LettersCard, { of: read });
    await vi.waitFor(() => expect(p.text('lettersCard.letter')).toEqual(['Schnupperbestätigung11.01.2027']));
    TestBed.resetTestingModule();
    const q = await render(LettersCard, { of: read }, false, Role.ROLE_TEACHER);
    expect(q.all('lettersCard')).toHaveLength(0);
    expect(read).toHaveBeenCalledTimes(1);
  });
});

const drafted = (more: object = {}) =>
  GetLetterDraftResponse.fromPartial({
    childName: 'Leo Keller',
    templates: [
      { id: 't1', name: 'Schulbestätigung' },
      { id: 't2', name: 'Austrittsbestätigung' },
    ],
    templateId: 't1',
    locales: ['de-CH', 'fr-CH'],
    text: { locale: 'de-CH', title: 'Bestätigung', body: '{Vorname} geht hier zur Schule.' },
    title: 'Bestätigung',
    body: 'Leo geht hier zur Schule.',
    households: [
      { guardianIds: ['g1'], names: 'Sandra Wyss', reachable: true },
      { guardianIds: ['g2'], names: 'Reto Wyss' },
    ],
    guardianIds: ['g1'],
    address: 'Sandra Wyss\nSeeweg 1',
    place: 'Spielhausen',
    datedOn: day(2027, 1, 11),
    years: [
      { id: 'y1', name: '2026/27' },
      { id: 'y2', name: '2027/28' },
    ],
    yearId: 'y1',
    leaders: [{ userId: 'karin', name: 'Karin Tobler', hasSignature: true }],
    signerUserId: 'karin',
    signerFunction: 'Schulleitung',
    fingerprint: 'f1',
    ...more,
  });

describe('Brief schreiben', () => {
  it('takes the address of the other household and what the office types, and writes what the page shows', async () => {
    const asked: GetLetterDraftRequest[] = [];
    const written: [string, GetLetterDraftRequest, string][] = [];
    let answer = drafted({ missing: ['Geburtsdatum'], open: ['values'] });
    const p = await render(WriteLetterPage, {
      draft: (r: GetLetterDraftRequest) => (asked.push(r), Promise.resolve(answer)),
      write: (key: string, r: GetLetterDraftRequest, print: string) => (
        written.push([key, r, print]),
        Promise.resolve()
      ),
    });
    expect(p.page.mayLeave()).toBe(true);
    expect(p.text('letters.preview.signer')[0]).toContain('Karin ToblerSchulleitung');
    expect(p.all('letters.household.post')).toHaveLength(1);
    await p.click('letters.create');
    expect(p.text('letters.failed')[0]).toContain('Es fehlt noch: fehlende Angaben.');
    expect(written).toEqual([]);

    await p.choose('letters.address', 'Sandra Wyss\nPostfach');
    expect(asked.at(-1)!.address).toBe('Sandra Wyss\nPostfach');
    answer = drafted({ missing: ['Geburtsdatum'], guardianIds: ['g2'], fingerprint: 'f2' });
    (p.all('letters.household')[1] as HTMLInputElement).click();
    await p.settle();
    // The address typed for one household never goes to the other.
    expect(asked.at(-1)).toMatchObject({ guardianIds: ['g2'], address: undefined });
    await p.choose('letters.missing.value', '4.5.2018');
    expect(asked.at(-1)!.values).toEqual([{ placeholder: 'Geburtsdatum', value: '4.5.2018' }]);
    await p.click('letters.text.change');
    await p.choose('letters.text.body', 'Ein eigener Text.');
    expect(asked.at(-1)!.text).toEqual({ locale: 'de-CH', title: 'Bestätigung', body: 'Ein eigener Text.' });
    expect((p.all('letters.template')[0] as HTMLSelectElement).disabled).toBe(true);
    expect(p.page.mayLeave()).not.toBe(true);
    await p.click('letters.create');
    expect(written).toHaveLength(1);
    expect(written[0]![1]).toMatchObject({ studentId: 'lina', guardianIds: ['g2'], datedOn: day(2027, 1, 11) });
    expect(written[0]![2]).toBe('f2');
    expect(p.navigate).toHaveBeenCalledWith(['/letters/of', 'lina'], { replaceUrl: true });
    expect(p.page.mayLeave()).toBe(true);
  });

  it('offers the address of the trial and names what the PDF cannot print', async () => {
    const asked: GetLetterDraftRequest[] = [];
    const trialAddress = 'Sandra Wyss\nAhornweg 4\n9998 Lernwil';
    let answer = drafted({ address: 'Sandra Wyss', trialAddress, unprintable: ['Ђ', '你'], windowLeft: true });
    const p = await render(WriteLetterPage, {
      draft: (r: GetLetterDraftRequest) => (asked.push(r), Promise.resolve(answer)),
    });
    expect(p.text('letters.trialAddress')[0]).toContain('Bitte prüfe, ob sie für');
    expect(p.text('letters.unprintable')[0]).toContain('ersetzt sie: Ђ 你');
    expect(p.all('letters.preview.address')[0]!.classList.contains('sk-lt-right')).toBe(false);
    answer = drafted({ address: trialAddress, trialAddress });
    await p.click('letters.trialAddress.use');
    expect(asked.at(-1)!.address).toBe(trialAddress);
    expect(p.all('letters.trialAddress.use')).toHaveLength(0);
    expect(p.all('letters.unprintable')).toHaveLength(0);
    expect(p.all('letters.preview.address')[0]!.classList.contains('sk-lt-right')).toBe(true);
  });

  it('says what is wrong with an input and shows a letter that changed meanwhile again', async () => {
    let answer = () => Promise.resolve(drafted());
    const p = await render(WriteLetterPage, {
      draft: () => answer(),
      write: () => refused(GrpcStatus.ABORTED, 'stale'),
    });
    await p.click('letters.create');
    expect(p.text('letters.failed')[0]).toContain('schau die Vorschau nochmals an');
    await p.click('letters.text.change');
    answer = () => refused(GrpcStatus.INVALID_ARGUMENT, 'placeholder:Lehrer') as never;
    await p.choose('letters.text.body', '{Lehrer}');
    expect(p.text('letters.failed')[0]).toContain('Den Platzhalter {Lehrer} gibt es nicht.');
    // The text stays to be corrected.
    expect(p.value('letters.text.body')).toBe('{Lehrer}');
    answer = () => Promise.resolve(drafted());
    await p.click('letters.text.reset');
    expect(p.all('letters.text.body')).toHaveLength(0);
    await p.choose('letters.date', '32.1.2027');
    expect(p.text('letters.failed')[0]).toContain('Bitte prüfe das Datum.');
  });

  it('writes about a trial child by post, and says when she is gone', async () => {
    let answer = () =>
      Promise.resolve(drafted({ households: [], guardianIds: [], leaders: [], signerUserId: '', open: ['signer'] }));
    const asked: GetLetterDraftRequest[] = [];
    const p = await render(WriteLetterPage, { draft: (r: GetLetterDraftRequest) => (asked.push(r), answer()) }, true);
    expect(asked[0]).toMatchObject({ studentId: '', trialChildId: 'lina' });
    expect(p.all('letters.postOnly')).toHaveLength(1);
    expect(p.text('letters.stillOpen')).toEqual(['Es fehlt noch: Unterschrift.']);
    answer = () => refused(GrpcStatus.NOT_FOUND, 'trial_child') as never;
    p.changed.set(1);
    await p.settle();
    expect(p.text('letters.unloaded')).toEqual(['Dieses Schnupperkind gibt es nicht mehr.']);
    expect(p.all('letters.create')).toHaveLength(0);
  });
});

const settings = GetLetterSettingsResponse.fromPartial({
  templates: [{ id: 't1', name: 'Schulbestätigung', texts: [{ locale: 'de-CH', title: 'A', body: 'B' }], version: 2n }],
  placeholders: ['Vorname', 'Name'],
  sites: [{ id: 's1', name: 'Spielhausen' }],
  leaders: [{ userId: 'karin', name: 'Karin Tobler' }],
  signers: [{ siteId: '', userId: 'karin' }],
  trialMonths: 6,
  letterYears: 1,
  version: 3n,
});

describe('Einstellungen der Briefe', () => {
  const signature = () =>
    Promise.resolve(GetOwnSignatureResponse.fromPartial({ function: 'Schulleitung', signs: true, leads: true }));

  it('changes a template in another language and lists the placeholders for an unknown one', async () => {
    const saved: unknown[] = [];
    let answer = () => refused(GrpcStatus.INVALID_ARGUMENT, 'placeholder:Klas') as Promise<void>;
    const p = await render(LetterSettingsPage, {
      signature,
      settings: () => Promise.resolve(settings),
      saveTemplate: (_: string, t: unknown) => (saved.push(t), answer()),
    });
    await p.click('letters.template.edit');
    await p.choose('letters.template.language', 'fr-CH');
    expect(p.value('letters.template.title')).toBe('');
    await p.type('letters.template.title', 'Attestation');
    await p.type('letters.template.body', 'Bonjour ');
    const body = p.all('letters.template.body')[0] as HTMLTextAreaElement;
    body.setSelectionRange(8, 8);
    await p.click('letters.placeholder');
    expect(body.value).toBe('Bonjour {Vorname}');
    await p.click('letters.template.save');
    expect(p.text('letters.template.failed')[0]).toContain(
      'Den Platzhalter {Klas} gibt es nicht. Möglich sind: {Vorname}, {Name}.',
    );
    answer = () => Promise.resolve();
    await p.click('letters.template.save');
    expect(saved.at(-1)).toEqual({
      id: 't1',
      name: 'Schulbestätigung',
      version: 2n,
      texts: [
        { locale: 'de-CH', title: 'A', body: 'B' },
        { locale: 'fr-CH', title: 'Attestation', body: 'Bonjour {Vorname}' },
      ],
    });
    expect(p.text('letters.template.saved')[0]).toContain('Gespeichert.');
  });

  it('asks before a shorter period deletes trial children', async () => {
    const saves: Record<string, unknown>[] = [];
    const p = await render(LetterSettingsPage, {
      signature,
      settings: () => Promise.resolve(settings),
      saveRules: (r: never) => (
        saves.push(r),
        Promise.resolve(answers[saves.length - 1] ?? { deletes: 0, deletesLetters: 0 })
      ),
    });
    const answers = [{ deletes: 2, deletesLetters: 5 }];
    await p.choose('letters.signer.site', 'karin', 1);
    await p.type('letters.years', '0');
    await p.choose('letters.window', 'left');
    await p.type('letters.months', '1');
    await p.click('letters.rules.save');
    expect(p.text('letters.months.ask')[0]).toContain('mit ihren Briefen: 2.');
    expect(p.text('letters.years.ask')[0]).toContain('ausgetretenen Kindern: 5.');
    expect(p.text('letters.rules.saved')).toEqual(['']);
    await p.click('letters.rules.save');
    expect(saves.map((s) => [s['trialMonths'], s['confirmedDeletions'], s['confirmedLetters']])).toEqual([
      [1, 0, 0],
      [1, 2, 5],
    ]);
    expect(saves[1]).toMatchObject({ letterYears: 0, windowLeft: true });
    expect(saves[1]!['signers']).toEqual([
      { siteId: '', userId: 'karin' },
      { siteId: 's1', userId: 'karin' },
    ]);
    expect(p.text('letters.rules.saved')[0]).toContain('Gespeichert.');
  });

  it('removes the own signature, and says when the picture cannot be opened', async () => {
    const saves: unknown[] = [];
    const p = await render(LetterSettingsPage, {
      settings: () => Promise.resolve(settings),
      signature: () =>
        Promise.resolve(
          GetOwnSignatureResponse.fromPartial({ unreadable: saves.length === 0, signs: true, leads: true }),
        ),
      saveSignature: (r: unknown) => (saves.push(r), Promise.resolve()),
    });
    expect(p.all('letters.signature.unreadable')).toHaveLength(1);
    await p.type('letters.function', 'Schulleiterin');
    await p.click('letters.signature.remove');
    await p.click('letters.signature.save');
    expect(saves[0]).toMatchObject({ function: 'Schulleiterin', removePicture: true });
    expect(p.all('letters.signature.none')).toHaveLength(1);
    expect(shown(new Uint8Array([255, 216]))).toBe('data:image/jpeg;base64,/9g=');
  });

  it('has no function for a coach, and nothing for whoever signs nothing', async () => {
    const saves: unknown[] = [];
    const mine = { signs: true, function: 'Schulleitung', picture: new Uint8Array([255, 216]) };
    const p = await render(SignatureCard, {
      signature: () => Promise.resolve(GetOwnSignatureResponse.fromPartial(mine)),
      saveSignature: (r: unknown) => (saves.push(r), Promise.resolve()),
    });
    expect([p.all('letters.function').length, p.all('letters.signature').length]).toEqual([0, 1]);
    await p.click('letters.signature.save');
    // She led the school before: her function goes with the next save, as the server wants it.
    expect(saves[0]).toMatchObject({ function: '', removePicture: false });
    TestBed.resetTestingModule();
    const nobody = await render(SignatureCard, {
      signature: () => Promise.resolve(GetOwnSignatureResponse.fromPartial({})),
    });
    expect(nobody.all('letters.signature.save')).toHaveLength(0);
  });

  it('shows whoever signs nothing any more her picture, to take it away and not to change it', async () => {
    for (const mine of [{ picture: new Uint8Array([255, 216]) }, { unreadable: true }]) {
      TestBed.resetTestingModule();
      const saves: unknown[] = [];
      const p = await render(SignatureCard, {
        signature: () => Promise.resolve(GetOwnSignatureResponse.fromPartial(saves.length === 0 ? mine : {})),
        saveSignature: (r: unknown) => (saves.push(r), Promise.resolve()),
      });
      expect(p.text('letters.signature.lead')[0]).toContain('Zurzeit unterschreibst du nichts');
      expect(p.all('letters.signature.file')).toHaveLength(0);
      expect(p.all('letters.signature.save')).toHaveLength(0);
      await p.click('letters.signature.remove');
      await p.click('letters.signature.save');
      expect(saves).toHaveLength(1);
      expect(saves[0]).toMatchObject({ removePicture: true });
      expect(p.all('letters.signature')).toHaveLength(0);
      expect(p.text('letters.signature.saved')[0]).toContain('Gespeichert.');
    }
  });
});

describe('Briefe der Schule bei den Eltern', () => {
  it('lists what was sent and says when one does not open', async () => {
    const p = await render(MyLettersPage, {
      mine: () => Promise.resolve([letter({ childName: 'Leo Keller' })]),
      open: () => refused(GrpcStatus.NOT_FOUND, 'letter'),
    });
    expect(p.text('letters.mine.letter')[0]).toContain('Leo Keller · 11.01.2027');
    await p.click('letters.open');
    expect(p.text('letters.failed')).toEqual(['Diesen Brief gibt es nicht mehr.']);
  });
});

describe('LettersApi', () => {
  it('puts a file together from its pieces and hears of changes', async () => {
    const asked: [string, unknown][] = [];
    const answers: Record<string, unknown> = {
      openLetter: of(
        { file: { data: new Uint8Array([1, 2]), fileName: 'Brief.pdf' } },
        { file: { data: new Uint8Array([3]), fileName: '' } },
      ),
      sendLetter: of({ sent: 2 }),
      listMyLetters: of({ letters: [letter()] }),
      saveLetterRules: of({ deletes: 3 }),
    };
    const request = (_: unknown, method: { name: string }, r: unknown) => {
      asked.push([method.name, r]);
      return answers[method.name.charAt(0).toLowerCase() + method.name.slice(1)] ?? of({});
    };
    const events = new Subject<unknown>();
    TestBed.configureTestingModule({
      providers: [
        LettersApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
        { provide: EventStream, useValue: { of: () => events, snapshots: EMPTY } },
      ],
    });
    const api = TestBed.inject(LettersApi);
    const was = api.changed();
    events.next({});
    expect(api.changed()).toBeGreaterThan(was);
    expect(await api.open('l1')).toMatchObject({ data: new Uint8Array([1, 2, 3]), fileName: 'Brief.pdf' });
    expect(await api.send('k', 'l1')).toBe(2);
    expect(await api.mine()).toHaveLength(1);
    expect(await api.saveRules({} as never)).toMatchObject({ deletes: 3 });
    await api.saveTemplate('k', {} as never);
    await api.removeTemplate('k', { id: 't', version: 2n } as never);
    await api.saveTrialChild('k', {} as never);
    await api.removeTrialChild('k', { id: 'c', version: 4n } as never);
    await api.write('k', {} as never, 'f');
    await api.remove('k', 'l1');
    await api.saveSignature({} as never);
    await Promise.all([api.settings(), api.signature(), api.trialChildren(), api.draft({} as never)]);
    await api.of({ studentId: 's', trialChildId: '' });
    expect(asked).toContainEqual(['WriteLetter', { idempotencyKey: 'k', letter: {}, fingerprint: 'f' }]);
    expect(asked).toContainEqual(['RemoveLetterTemplate', { idempotencyKey: 'k', id: 't', version: 2n }]);
    expect(asked).toContainEqual(['RemoveTrialChild', { idempotencyKey: 'k', id: 'c', version: 4n }]);
    expect(asked).toHaveLength(16);
  });
});

describe('Briefe im Protokoll', () => {
  it('says what was done without a text, and leaves other entries alone', async () => {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    const say = (action: string, field: string, before = '', after = '') =>
      letterChange(i18n, { action, field, before, after });
    expect(say('LETTER_CHANGED', 'letter_sent', '', 'Schulbestätigung')).toBe(
      'Brief an die Eltern gesendet: Schulbestätigung',
    );
    expect(say('LETTER_SETTINGS_CHANGED', 'letter_template', '', 'Neu')).toBe('Vorlage für Briefe: – → Neu');
    expect(say('TRIAL_CHILD_CHANGED', 'trial_over')).toBe('Schnupperkind nach der Frist gelöscht');
    expect(say('LETTER_SETTINGS_CHANGED', 'letter_window', 'right', 'left')).toBe('Fenster des Umschlags: links');
    expect(say('LETTER_SETTINGS_CHANGED', 'letter_window', 'left', 'right')).toBe('Fenster des Umschlags: rechts');
    expect(say('SETTINGS_CHANGED', 'letter_sent')).toBeUndefined();
  });
});

// UJ-19.S52: the form of a new student starts from the trial child of its address, and goes on without her when she is gone.
describe('injectTrial', () => {
  async function start(asked: string, trialChildren: () => Promise<unknown>) {
    const route = { snapshot: { queryParamMap: convertToParamMap(asked ? { trial: asked } : {}) } };
    TestBed.configureTestingModule({
      providers: [
        { provide: LettersApi, useValue: { trialChildren } },
        { provide: ActivatedRoute, useValue: route },
      ],
    });
    const names: string[] = [];
    const trial = TestBed.runInInjectionContext(() => injectTrial((c) => names.push(`${c.firstName} ${c.lastName}`)));
    for (let turn = 0; turn < 5; turn++) await Promise.resolve();
    return { trial, names };
  }
  const children = [{ id: 'lina', firstName: 'Lina', lastName: 'Baumann' }];

  it('fills the form once and lets go of a child somebody else enrolled', async () => {
    const { trial, names } = await start('lina', () => Promise.resolve({ children }));
    expect([trial.id(), trial.note(), trial.waits(), names]).toEqual([
      'lina',
      'people.new.trial',
      false,
      ['Lina Baumann'],
    ]);
    expect(trial.lost(new Error('offline'))).toBe(false);
    expect(trial.id()).toBe('lina');
    expect(trial.lost(new GrpcError(GrpcStatus.NOT_FOUND, 'trial_child'))).toBe(true);
    expect([trial.id(), trial.note(), trial.named('Lina', 'Baumann')]).toEqual(['', undefined, []]);
  });

  it('knows a child who is gone from an answer that did not come, and lets nobody save before', async () => {
    const gone = await start('mia', () => Promise.resolve({ children }));
    expect([gone.trial.id(), gone.trial.note(), gone.trial.waits(), gone.names]).toEqual([
      '',
      'people.new.trialGone',
      false,
      [],
    ]);
    TestBed.resetTestingModule();
    let answer = () => refused(GrpcStatus.UNAVAILABLE, 'x') as Promise<unknown>;
    const { trial, names } = await start('lina', () => answer());
    expect([trial.note(), trial.waits(), trial.unread(), names]).toEqual(['people.new.trialUnread', true, true, []]);
    answer = () => Promise.resolve({ children });
    const again = trial.retry();
    expect([trial.note(), trial.waits()]).toEqual(['people.new.trialLoading', true]);
    await again;
    expect([trial.id(), trial.waits(), names]).toEqual(['lina', false, ['Lina Baumann']]);
  });

  it('names an open trial child with the name that is typed, however it is written', async () => {
    const { trial, names } = await start('', () =>
      Promise.resolve({ children: [...children, { id: 'zoe', firstName: 'Zoé', lastName: 'Frei Wyss' }] }),
    );
    expect([trial.id(), trial.note(), trial.waits(), names]).toEqual(['', undefined, false, []]);
    expect([trial.named('Lina', ''), trial.named('Lina', 'Frei')]).toEqual([[], []]);
    const [zoe] = trial.named(' zoe', 'Frei-Wyss ');
    expect(zoe!.id).toBe('zoe');
    trial.take(zoe!);
    expect([trial.id(), names, trial.named('Zoé', 'Frei Wyss')]).toEqual(['zoe', ['Zoé Frei Wyss'], []]);
    TestBed.resetTestingModule();
    const unread = await start('', () => refused(GrpcStatus.UNAVAILABLE, 'x'));
    expect([unread.trial.note(), unread.trial.waits()]).toEqual([undefined, false]);
  });
});

it('writes an address in one line', () => {
  const address = { street: 'Ahornweg', buildingNumber: '4', postalCode: '9998', town: 'Lernwil', countryCode: 'CH' };
  expect(addressLine(address)).toBe('Ahornweg 4, 9998 Lernwil');
  expect(addressLine({ ...address, street: '', buildingNumber: '', countryCode: 'LI' })).toBe('9998 Lernwil, LI');
  expect(addressLine(undefined)).toBe('');
});
