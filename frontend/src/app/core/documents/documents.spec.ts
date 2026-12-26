import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { EMPTY, Subject, of } from 'rxjs';
import { vi } from 'vitest';
import {
  DocumentKind,
  DocumentStateKind,
  DocumentStatePerson,
  DocumentStatus,
  DocumentsChanged,
  GetDocumentSettingsResponse,
  PersonDocuments,
} from '../../../gen/schulkern/core/v1/documents';
import { ListHead } from '../../../gen/schulkern/core/v1/lists';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { AuthError } from '../auth/auth.service';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { listsDictionary } from '../lists/lists.i18n';
import { PageOwner } from '../page-owner';
import { emergencyListChange } from '../people/emergency-list-audit';
import { peopleDictionary } from '../people/people.i18n';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { ChildDocumentsPage } from './child-documents.page';
import { DocumentListPage } from './document-list.page';
import { DocumentSettingsPage } from './document-settings.page';
import { DocumentsCard } from './documents-card';
import { DocumentRefused, DocumentsApi, MAX_DOCUMENT_BYTES } from './documents.api';
import { documentsDictionary } from './documents.i18n';
import { MyDocumentsPage } from './my-documents.page';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const { DOCUMENT_STATUS_MISSING, DOCUMENT_STATUS_WAITING, DOCUMENT_STATUS_FILED, DOCUMENT_STATUS_NOT_NEEDED } =
  DocumentStatus;
const AT = new Date('2027-01-11T08:00:00+01:00');
const day = (year: number, month: number, d: number) => ({ year, month, day: d });

/** Renders a page against the answers in api; the second factor is given at once unless `run` says otherwise. */
async function render<T>(component: Type<T>, api: Record<string, unknown>, run?: unknown, team = false) {
  const changed = signal<{ studentId: string } | null>(null);
  const useValue = { changed, choose: () => Promise.resolve(), ...api };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: DocumentsApi, useValue },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { data: { team }, queryParamMap: convertToParamMap({}) },
          paramMap: of(convertToParamMap({ id: 'leo' })),
        },
      },
      {
        provide: SessionStore,
        useValue: { view: () => Role.ROLE_SCHOOL_ADMIN, me: () => null, features: () => [] },
      },
      { provide: StepUp, useValue: { run: run ?? ((command: () => Promise<unknown>) => command()) } },
    ],
  });
  TestBed.overrideComponent(DocumentsCard, { set: { providers: [{ provide: DocumentsApi, useValue }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('documents', documentsDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('people', peopleDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  if (component === (DocumentsCard as unknown)) fixture.componentRef.setInput('studentId', 'leo');
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const field = async (id: string, set: (e: HTMLInputElement) => void, event: string) => {
    const input = all(id)[0] as HTMLInputElement;
    set(input);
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
    type: (id: string, text: string) => field(id, (e) => (e.value = text), 'input'),
    choose: (id: string, value: string) => field(id, (e) => (e.value = value), 'change'),
    tick: (id: string, on = true) => field(id, (e) => (e.checked = on), 'change'),
    send: (name: string) => {
      const files = new DataTransfer();
      files.items.add(new File(['%PDF-'], name));
      return field('documents.upload', (e) => (e.files = files.files), 'change');
    },
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

const file = (more: object = {}) => ({
  documentId: 'd1',
  fileName: 'Zahnkontrolle.pdf',
  uploadedAt: AT,
  datedOn: day(2027, 1, 11),
  current: true,
  mayOpen: true,
  ...more,
});
const state = (more: object = {}) => ({
  kindId: 'k1',
  name: 'Zahnarztbestätigung',
  required: true,
  status: DOCUMENT_STATUS_MISSING,
  maySend: true,
  ...more,
});
const person = (states: object[], more: object = {}) =>
  PersonDocuments.fromPartial({ studentId: 'leo', name: 'Leo Keller', states, ...more });
const office = () => state({ mayMark: true, paperOk: true, documents: [file({ mayCheck: true, mayDelete: true })] });

describe('Dokumente der Familie', () => {
  it('sends a file, says why one does not go, and keeps nothing half done', async () => {
    const sent: unknown[] = [];
    let send: () => Promise<void> = () => Promise.reject(new DocumentRefused('type'));
    let now = person([state()]);
    const p = await render(MyDocumentsPage, {
      mine: () => Promise.resolve({ people: [now] }),
      send: (to: unknown, f: File) => (sent.push([to, f.name]), send()),
    });
    expect(p.text('documents.status')).toEqual(['fehlt noch']);
    await p.send('Notiz.docx');
    expect(p.text('documents.problem')).toEqual(['Es gehen nur PDF, JPEG und PNG.']);
    send = () => {
      now = person([state({ status: DOCUMENT_STATUS_WAITING, documents: [file({ mayDelete: true })] })]);
      return Promise.resolve();
    };
    await p.send('Zahn.pdf');
    expect(p.text('documents.problem')).toEqual([]);
    expect(p.text('documents.done')).toEqual(['Gesendet. Die Schule prüft das Dokument.']);
    expect(p.text('documents.status')).toEqual(['wartet auf Prüfung']);
    expect(sent.at(-1)).toEqual([{ studentId: 'leo', userId: '', kindId: 'k1', day: '', until: '' }, 'Zahn.pdf']);
  });

  it('asks for the last day where a kind has one', async () => {
    const sent: unknown[] = [];
    const p = await render(MyDocumentsPage, {
      mine: () => Promise.resolve({ people: [person([state({ needsUntil: true })])] }),
      send: (to: unknown) => (sent.push(to), Promise.resolve()),
    });
    await p.click('documents.send');
    await p.send('Ausweis.pdf');
    expect(p.text('documents.problem')[0]).toContain('Dieses Datum geht nicht');
    await p.type('documents.until', '30.06.2027');
    expect(p.page.mayLeave()).not.toBe(true);
    await p.send('Ausweis.pdf');
    expect(sent).toEqual([{ studentId: 'leo', userId: '', kindId: 'k1', day: '', until: '2027-06-30' }]);
    expect(p.page.mayLeave()).toBe(true);
  });

  it('says that nothing loaded, and shows only the newest answer', async () => {
    const waiting: ((p: { people: PersonDocuments[] }) => void)[] = [];
    let mine: () => Promise<unknown> = () => refused(GrpcStatus.UNAVAILABLE, 'x');
    const p = await render(MyDocumentsPage, { mine: () => mine() });
    expect(p.all('documents.unloaded')).toHaveLength(1);
    mine = () => new Promise((r) => waiting.push(r as never));
    p.changed.set({ studentId: '' });
    await p.settle();
    p.changed.set({ studentId: '' });
    await p.settle();
    waiting[1]!({ people: [person([], { name: 'Neu' })] });
    await p.settle();
    waiting[0]!({ people: [person([], { name: 'Alt' })] });
    await p.settle();
    expect(p.text('documents.child.name')).toEqual(['Neu']);
    expect(p.all('documents.unloaded')).toHaveLength(0);
  });
});

describe('Dokumente eines Kindes', () => {
  it('keeps what is typed while the page follows, and sends the same command again', async () => {
    const calls: string[][] = [];
    let back: () => Promise<void> = () => refused(GrpcStatus.UNAVAILABLE, 'x');
    const p = await render(ChildDocumentsPage, {
      of: () => Promise.resolve(person([office()])),
      sendBack: (...c: string[]) => (calls.push(c), back()),
    });
    await p.click('documents.return');
    await p.click('documents.save');
    expect(p.text('documents.problem')).toEqual(['Bitte schreib kurz, warum.']);
    await p.type('documents.text', 'Seite 2 fehlt');
    p.changed.set({ studentId: 'leo' });
    await p.settle();
    expect((p.all('documents.text')[0] as HTMLTextAreaElement).value).toBe('Seite 2 fehlt');
    await p.click('documents.save');
    expect(p.text('documents.problem')[0]).toContain('nicht geklappt');
    back = () => Promise.resolve();
    await p.click('documents.save');
    expect(calls).toHaveLength(2);
    expect(calls[0]).toEqual(calls[1]);
    expect(p.text('documents.done')).toEqual(['Zurückgegeben. Die Familie ist informiert.']);
    expect(p.all('documents.form')).toHaveLength(0);
  });

  it('notes paper and a reason, takes a note back, and stays silent when the second factor is not given', async () => {
    const marks: object[] = [];
    let cancel = false;
    let now = person([office()]);
    const p = await render(
      ChildDocumentsPage,
      { of: () => Promise.resolve(now), mark: (r: object) => (marks.push(r), Promise.resolve()) },
      (command: () => Promise<unknown>) => (cancel ? Promise.reject(new StepUpCancelled()) : command()),
    );
    await p.click('documents.onPaper');
    await p.click('documents.save');
    expect(p.text('documents.problem')[0]).toContain('Dieses Datum geht nicht');
    await p.type('documents.day', '08.01.2027');
    await p.click('documents.save');
    expect(marks.at(-1)).toMatchObject({ studentId: 'leo', kindId: 'k1', mark: 2, day: day(2027, 1, 8) });
    await p.click('documents.unneeded');
    await p.type('documents.text', 'zieht weg');
    cancel = true;
    await p.click('documents.save');
    expect(p.text('documents.problem')).toEqual([]);
    expect(p.all('documents.form')).toHaveLength(1);
    cancel = false;
    now = person([state({ mayMark: true, status: DOCUMENT_STATUS_NOT_NEEDED, reason: 'zieht weg' })]);
    await p.click('documents.save');
    expect(p.text('documents.reason')).toEqual(['Nicht nötig: zieht weg']);
    await p.click('documents.takeBack');
    expect(marks.at(-1)).toMatchObject({ mark: 0 });
  });

  it('lets the school leadership restore, delete for good and move', async () => {
    const calls: unknown[][] = [];
    const bin = file({ documentId: 'd2', current: false, checkedAt: AT, inBinUntil: day(2027, 2, 10) });
    const p = await render(ChildDocumentsPage, {
      of: () =>
        Promise.resolve(
          person([state({ bin: true, documents: [file({ checkedAt: AT }), bin] })], { mayCorrect: true }),
        ),
      states: () =>
        Promise.resolve({
          head: ListHead.fromPartial({}),
          kinds: [],
          people: [
            { studentId: 'leo', firstName: 'Leo', lastName: 'Keller', className: '3./4. Klasse' },
            { studentId: 'norah', firstName: 'Norah', lastName: 'Keller', className: 'OS 7/8' },
          ],
        }),
      settle: (...c: unknown[]) => (calls.push(c.slice(1)), Promise.resolve()),
      correct: (r: object) => (calls.push([r]), refused(GrpcStatus.FAILED_PRECONDITION, 'unreadable')),
    });
    expect(p.text('documents.file.meta')[1]).toContain('im Papierkorb bis 10.02.2027');
    await p.click('documents.restore');
    await p.click('documents.forGood');
    await p.click('documents.delete.yes');
    expect(calls).toEqual([
      [{ studentId: 'leo', userId: '' }, 'd2', true],
      [{ studentId: 'leo', userId: '' }, 'd2', false],
    ]);
    await p.click('documents.correct');
    expect([...p.all('documents.to')[0]!.querySelectorAll('option')].map((o) => o.textContent)).toEqual([
      'Zu niemandem hier: sperren',
      'Keller Norah, OS 7/8',
    ]);
    await p.choose('documents.to', 'norah');
    await p.type('documents.text', 'Schwester');
    await p.click('documents.save');
    expect(calls.at(-1)).toMatchObject([{ studentId: 'leo', documentId: 'd1', to: 'norah', reason: 'Schwester' }]);
    expect(p.text('documents.problem')[0]).toContain('lässt sich nicht öffnen');
  });

  it('shuts for whoever may not read any more', async () => {
    let read: () => Promise<unknown> = () => Promise.resolve(person([office()]));
    const p = await render(ChildDocumentsPage, { of: () => read() });
    expect(p.all('documents.kind')).toHaveLength(1);
    read = () => refused(GrpcStatus.PERMISSION_DENIED, 'student');
    p.changed.set({ studentId: 'leo' });
    await p.settle();
    expect(p.all('documents.kind')).toHaveLength(0);
    expect(p.all('documents.denied')).toHaveLength(1);
  });
});

describe('Was fehlt noch?', () => {
  const mark = (kind: number, status: DocumentStatus, earlierYears: string[] = []) => ({ kind, status, earlierYears });
  const list = (more: object = {}) => ({
    head: ListHead.fromPartial({}),
    kinds: [
      DocumentStateKind.fromPartial({ kindId: 'k1', name: 'Vertrag' }),
      DocumentStateKind.fromPartial({ kindId: 'k2', name: 'Zahnarzt', sendOn: day(2027, 1, 11), ...more }),
    ],
    people: [
      DocumentStatePerson.fromPartial({
        studentId: 'leo',
        firstName: 'Leo',
        lastName: 'Keller',
        className: '3./4. Klasse',
        marks: [mark(0, DOCUMENT_STATUS_FILED, ['2025/26']), mark(1, DOCUMENT_STATUS_MISSING)],
      }),
      DocumentStatePerson.fromPartial({
        studentId: 'mia',
        firstName: 'Mia',
        lastName: 'Aebi',
        className: 'OS 7/8',
        marks: [mark(0, DOCUMENT_STATUS_MISSING), mark(1, DOCUMENT_STATUS_FILED)],
      }),
    ],
  });

  it('opens with what is missing, filters, and prints what is shown', async () => {
    const printed: object[] = [];
    const p = await render(DocumentListPage, {
      states: () => Promise.resolve(list()),
      print: (r: object) => (printed.push(r), refused(GrpcStatus.UNAVAILABLE, 'x')),
    });
    expect(p.text('documents.row.name')).toEqual(['Aebi Mia', 'Keller Leo']);
    expect(p.text('documents.row.mark')).toEqual(['Vertragfehlt noch', 'Zahnarztfehlt noch']);
    await p.choose('documents.filter.kind', 'k1');
    expect(p.text('documents.row.name')).toEqual(['Aebi Mia']);
    await p.choose('documents.filter.status', '0');
    await p.choose('documents.filter.class', '3./4. Klasse');
    expect(p.text('documents.row.mark')).toEqual(['Vertragabgegeben']);
    await p.click('documents.pdf');
    expect(printed).toMatchObject([{ ids: ['leo'], kindId: 'k1', status: 0 }]);
    expect(p.text('documents.problem')[0]).toContain('nicht geklappt');
    await p.choose('documents.filter.year', '2025/26');
    expect(p.text('documents.row.name')).toEqual(['Keller Leo']);
    expect(p.all('documents.pdf')).toHaveLength(0);
  });

  it('sends a letter after a question, and says when somebody else was faster', async () => {
    let now = list();
    const keys: string[] = [];
    let send: () => Promise<number> = () => refused(GrpcStatus.UNAVAILABLE, 'x');
    const p = await render(DocumentListPage, {
      states: () => Promise.resolve(now),
      sendLetter: (key: string) => (keys.push(key), send()),
    });
    await p.click('documents.letter.send');
    expect(keys).toEqual([]);
    expect(p.text('documents.letter.yes')).toEqual(['An 1 Familien senden']);
    await p.click('documents.letter.yes');
    send = () => ((now = list({ sentAt: AT })), refused(GrpcStatus.FAILED_PRECONDITION, 'sent'));
    await p.click('documents.letter.yes');
    expect(keys[0]).toBe(keys[1]);
    expect(p.text('documents.problem')).toEqual(['Diese Mitteilung ist schon gesendet.']);
    expect(p.all('documents.letter')).toHaveLength(0);
  });
});

describe('Dokumente in den Einstellungen', () => {
  const kind = (more: object = {}) =>
    DocumentKind.fromPartial({
      kindId: 'k1',
      name: 'Vertrag',
      required: true,
      frequency: 1,
      warnDays: 60,
      archive: true,
      office: 1,
      keptYears: 1,
      rowVersion: 3n,
      scope: {},
      letter: {},
      documents: 1,
      ...more,
    });

  it('checks what is typed, saves it, and says when somebody else saved', async () => {
    const saved: DocumentKind[] = [];
    let save: (k: DocumentKind) => Promise<DocumentKind> = () => refused(GrpcStatus.ABORTED, 'stale') as never;
    const p = await render(DocumentSettingsPage, {
      settings: () =>
        Promise.resolve(GetDocumentSettingsResponse.fromPartial({ kinds: [kind()], classNames: ['3./4. Klasse'] })),
      saveKind: async (_: string, k: DocumentKind) => (saved.push(k), { kind: await save(k), deletes: 0 }),
    });
    await p.click('documents.set.edit');
    await p.choose('documents.set.often', '3');
    await p.type('documents.set.everyYears', '5');
    await p.type('documents.set.warnDays', 'bald');
    await p.click('documents.set.save');
    expect(p.text('documents.set.failed')).toEqual(['Bitte gib 1 bis 365 Tage ein.']);
    await p.type('documents.set.warnDays', '30');
    await p.choose('documents.set.handling', 'bin');
    await p.type('documents.set.keptYears', '');
    await p.tick('documents.set.class');
    await p.click('documents.set.save');
    expect(p.text('documents.set.failed')[0]).toContain('Jemand anderes');
    expect(saved.at(-1)).toMatchObject({
      everyYears: 5,
      warnDays: 30,
      bin: true,
      archive: false,
      keptYears: undefined,
      scope: { classNames: ['3./4. Klasse'] },
      rowVersion: 3n,
    });
    save = (k) => Promise.resolve({ ...k, rowVersion: 4n });
    await p.click('documents.set.save');
    expect(p.text('documents.set.saved')).toEqual(['Gespeichert.']);
    expect(p.page.mayLeave()).toBe(true);
  });

  it('asks before a shorter time deletes documents for good, and asks again after another change', async () => {
    const confirmed: number[] = [];
    const p = await render(DocumentSettingsPage, {
      settings: () => Promise.resolve(GetDocumentSettingsResponse.fromPartial({ kinds: [kind()] })),
      saveKind: (_: string, k: DocumentKind, _drop: boolean, n: number) => (
        confirmed.push(n),
        Promise.resolve(n < 3 ? { kind: undefined, deletes: 3 } : { kind: k, deletes: 0 })
      ),
    });
    await p.click('documents.set.edit');
    await p.type('documents.set.keptYears', '0');
    await p.click('documents.set.save');
    expect(p.text('documents.set.deletes')[0]).toContain('3 Dokumente endgültig gelöscht');
    expect(p.text('documents.set.save')).toEqual(['Speichern und löschen']);
    expect(p.text('documents.set.saved')).toEqual(['']);
    await p.type('documents.set.name', 'Vertrag, neu');
    expect(p.all('documents.set.deletes')).toHaveLength(0);
    await p.click('documents.set.save');
    await p.click('documents.set.save');
    expect(confirmed).toEqual([0, 0, 3]);
    expect(p.text('documents.set.saved')).toEqual(['Gespeichert.']);
  });

  it('removes a kind only after a question, and says when it holds documents', async () => {
    let asked = 0;
    const p = await render(DocumentSettingsPage, {
      settings: () => Promise.resolve(GetDocumentSettingsResponse.fromPartial({ kinds: [kind({ documents: 0 })] })),
      removeKind: () => (asked++, refused(GrpcStatus.FAILED_PRECONDITION, 'in_use')),
    });
    await p.click('documents.set.remove');
    expect(asked).toBe(0);
    await p.click('documents.set.remove.yes');
    expect(asked).toBe(1);
    expect(p.text('documents.set.failed')).toEqual(['Hier liegen Dokumente. Du kannst es nur ausschalten.']);
  });
});

describe('Dokumente des Teams', () => {
  const petra = (states: object[], more: object = {}) => person(states, { studentId: '', userId: 'petra', ...more });

  it('stand on the own page, and speak of no family', async () => {
    const p = await render(MyDocumentsPage, {
      mine: () => Promise.resolve({ people: [person([])], own: petra([]) }),
    });
    expect(p.all('documents.child')).toHaveLength(1);
    expect(p.text('documents.own')[0]).toContain('Meine Dokumente');
    expect(p.text('documents.none')).toEqual([
      'Für dieses Kind braucht es keine Dokumente.',
      'Hier braucht es keine Dokumente.',
    ]);
  });

  it('are sent back to the person, and moved to another one of the team', async () => {
    const calls: unknown[][] = [];
    const p = await render(
      ChildDocumentsPage,
      {
        of: (o: object) => (calls.push([o]), Promise.resolve(petra([office()], { mayCorrect: true }))),
        states: (team: boolean) => (
          calls.push([team]),
          Promise.resolve({ people: [{ userId: 'lukas', firstName: 'Lukas', lastName: 'Meier', className: '' }] })
        ),
        sendBack: (...c: unknown[]) => (calls.push(c.slice(1)), Promise.resolve()),
      },
      undefined,
      true,
    );
    expect(calls).toEqual([[{ studentId: '', userId: 'leo' }]]);
    await p.click('documents.return');
    await p.type('documents.text', 'unlesbar');
    await p.click('documents.save');
    expect(calls[1]).toEqual([{ studentId: '', userId: 'petra' }, 'd1', 'unlesbar']);
    expect(p.text('documents.done')).toEqual(['Zurückgegeben. Die Person ist informiert.']);
    await p.click('documents.correct');
    expect(calls.at(-1)).toEqual([true]);
    expect(p.all('documents.to')[0]!.textContent).toContain('Meier Lukas');
  });

  it('are listed by site and function; who has no site works at every one', async () => {
    const printed: object[] = [];
    const one = (userId: string, lastName: string, roles: Role[], siteIds: string[]) =>
      DocumentStatePerson.fromPartial({
        userId,
        firstName: 'X',
        lastName,
        roles,
        siteIds,
        marks: [{ kind: 0, status: DOCUMENT_STATUS_MISSING }],
      });
    const p = await render(
      DocumentListPage,
      {
        states: () =>
          Promise.resolve({
            head: ListHead.fromPartial({
              sites: [
                { id: 's1', name: 'Haus' },
                { id: 's2', name: 'Wald' },
              ],
            }),
            kinds: [DocumentStateKind.fromPartial({ kindId: 'k1', name: 'Vertrag', sendOn: day(2027, 1, 11) })],
            people: [
              // She starts in February, and gets no message before.
              { ...one('d', 'Dahl', [Role.ROLE_FINANCE_ADMIN], ['s1']), startsOn: day(2027, 2, 1) },
              one('a', 'Aebi', [Role.ROLE_TEACHER], ['s1']),
              one('b', 'Brun', [Role.ROLE_SECRETARY], ['s2']),
              one('c', 'Cina', [Role.ROLE_TEACHER], []),
            ],
          }),
        print: (r: object) => (printed.push(r), refused(GrpcStatus.UNAVAILABLE, 'x')),
      },
      undefined,
      true,
    );
    expect(p.text('documents.row.name')).toEqual(['Aebi X', 'Brun X', 'Cina X', 'Dahl X']);
    expect(p.text('documents.row.starts')).toEqual(['kommt am 01.02.2027']);
    expect(p.text('documents.letter')[0]).toContain('3');
    await p.choose('documents.filter.site', 's2');
    expect(p.text('documents.row.name')).toEqual(['Brun X', 'Cina X']);
    await p.choose('documents.filter.role', `${Role.ROLE_TEACHER}`);
    expect(p.text('documents.row.name')).toEqual(['Cina X']);
    await p.click('documents.pdf');
    expect(printed).toMatchObject([{ ids: ['c'], team: true }]);
  });

  it('get their kinds by function or person in the settings, and never what is of the children', async () => {
    const saved: DocumentKind[] = [];
    const p = await render(DocumentSettingsPage, {
      settings: () =>
        Promise.resolve(
          GetDocumentSettingsResponse.fromPartial({
            levels: [{ id: 'l1', name: 'OS' }],
            team: [{ id: 'petra', name: 'Lang Petra' }],
          }),
        ),
      saveKind: (_: string, k: DocumentKind) => (saved.push(k), Promise.resolve({ kind: k, deletes: 0 })),
    });
    await p.click('documents.set.add');
    await p.tick('documents.set.level');
    await p.choose('documents.set.about', 'team');
    expect(p.all('documents.set.level')).toHaveLength(0);
    expect(p.all('documents.set.coach')).toHaveLength(0);
    await p.type('documents.set.name', 'Ausweis');
    await p.tick('documents.set.role');
    await p.click('documents.set.save');
    expect(saved[0]).toMatchObject({ team: true, office: 1, scope: { roles: [Role.ROLE_TEACHER], levelIds: [] } });
    await p.tick('documents.set.single');
    await p.tick('documents.set.child');
    await p.click('documents.set.save');
    expect(saved[1]).toMatchObject({ scope: { onlyPeople: true, userIds: ['petra'], studentIds: [] } });
  });
});

describe('Dokumente auf der Seite des Kindes', () => {
  it('shows each kind, and nothing for whoever may not read', async () => {
    let read: () => Promise<unknown> = () => Promise.resolve(person([state()]));
    const p = await render(DocumentsCard, { card: () => read() });
    await expect.poll(() => p.text('documentsCard.kind')).toEqual(['Zahnarztbestätigungfehlt noch']);
    read = () => Promise.resolve(undefined);
    p.changed.set({ studentId: 'leo' });
    await p.settle();
    expect(p.all('documentsCard')).toHaveLength(0);
  });
});

describe('DocumentsApi', () => {
  const events = new Subject<{ payload: Uint8Array }>();
  const api = (answers: Response[]) => {
    const asked: [string, RequestInit][] = [];
    TestBed.configureTestingModule({
      providers: [
        DocumentsApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}) } },
        {
          provide: EventStream,
          useValue: { of: (type: string) => (type.endsWith('DocumentsChanged') ? events : EMPTY), snapshots: EMPTY },
        },
        {
          provide: PageOwner,
          useValue: { fetch: (a: string, i: RequestInit) => (asked.push([a, i]), Promise.resolve(answers.shift()!)) },
        },
      ],
    });
    return { asked, api: TestBed.inject(DocumentsApi) };
  };
  const to = { studentId: 'leo', userId: '', kindId: 'k1', day: '', until: '2027-06-30' };
  const pdf = new File(['%PDF-'], 'Zahn.pdf');

  it('renews a session that has run out once, and never puts the name into the address', async () => {
    const { asked, api: a } = api([
      new Response('', { status: 401 }),
      new Response('', { status: 200 }),
      new Response(null, { status: 204 }),
    ]);
    await a.send(to, pdf);
    expect(asked.map(([address]) => address)).toEqual([
      '/api/documents?student=leo&kind=k1&until=2027-06-30',
      '/auth/refresh',
      '/api/documents?student=leo&kind=k1&until=2027-06-30',
    ]);
  });

  it('names a member of the team in the place of a child', async () => {
    const { asked, api: a } = api([new Response(null, { status: 204 })]);
    await a.send({ studentId: '', userId: 'petra', kindId: 'k1', day: '', until: '' }, pdf);
    expect(asked[0]![0]).toBe('/api/documents?user=petra&kind=k1');
    events.next({ payload: DocumentsChanged.encode(DocumentsChanged.fromPartial({ userId: 'petra' })).finish() });
    expect([a.changed('petra'), a.changed('leo')]).toEqual([1, 0]);
  });

  it('counts what happens to two children at once for each of them', () => {
    const { api: a } = api([]);
    for (const studentId of ['leo', 'norah', ''])
      events.next({ payload: DocumentsChanged.encode(DocumentsChanged.fromPartial({ studentId })).finish() });
    expect([a.changed('leo'), a.changed('norah'), a.changed('mia'), a.changed()]).toEqual([2, 2, 1, 3]);
  });

  it('says why a file does not go', async () => {
    const no = (error: string) => new Response(JSON.stringify({ error }), { status: 400 });
    const { asked, api: a } = api([no('too_many'), no('step_up_required'), new Response('x', { status: 500 })]);
    await expect(a.send(to, pdf)).rejects.toMatchObject({ problem: 'too_many' });
    await expect(a.sendLetterFile('k1', pdf)).rejects.toBeInstanceOf(AuthError);
    await expect(a.send(to, pdf)).rejects.toMatchObject({ problem: 'other' });
    const big = new File([], 'gross.pdf');
    Object.defineProperty(big, 'size', { value: MAX_DOCUMENT_BYTES + 1 });
    await expect(a.send(to, big)).rejects.toMatchObject({ problem: 'size' });
    expect(asked).toHaveLength(3);
  });
});

it('names the kind and the years in the audit trail', async () => {
  const p = await render(DocumentsCard, { card: () => Promise.resolve(person([])) });
  const line = (after: object) =>
    emergencyListChange(p.i18n, { action: 'DOCUMENT_KIND_CHANGED', before: '', after: JSON.stringify(after) });
  expect(JSON.stringify(line({ name: 'Vertrag', kept_years: 10 }))).toContain('Vertrag');
  const team = { action: 'STAFF_DOCUMENTS', before: '', after: 'DOCUMENT_OPENED' };
  expect(emergencyListChange(p.i18n, team)).toBe('geöffnet');
});
