import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { vi } from 'vitest';
import { ListHead } from '../../../gen/schulkern/core/v1/lists';
import { Role } from '../../../gen/schulkern/core/v1/session';
import {
  DiagnosisRow,
  GetDiagnosisResponse,
  GetDiagnosisSettingsResponse,
} from '../../../gen/schulkern/health/v1/diagnoses';
import { AuthError } from '../../core/auth/auth.service';
import { StepUp, StepUpCancelled } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { listsDictionary } from '../../core/lists/lists.i18n';
import { PageOwner } from '../../core/page-owner';
import { emergencyListChange } from '../../core/people/emergency-list-audit';
import { peopleDictionary } from '../../core/people/people.i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { DiagnosesApi, DocumentRefused, MAX_DOCUMENT_BYTES } from './diagnoses.api';
import { DiagnosesPage } from './diagnoses.page';
import { DiagnosisCard, sizeOf } from './diagnosis-card';
import { DiagnosisSettings } from './diagnosis-settings';
import { DiagnosisPage } from './diagnosis.page';
import { healthDictionary } from './health.i18n';

const refused = (code: GrpcStatus, message: string) => Promise.reject(new GrpcError(code, message));
const NO_FACTOR = () => refused(GrpcStatus.FAILED_PRECONDITION, 'STEP_UP_REQUIRED');

/** Renders a component against the answers in api; the second factor is given at once unless `run` says otherwise. */
async function render<T>(
  component: Type<T>,
  api: Record<string, unknown>,
  more: { view?: Role; run?: unknown; family?: boolean } = {},
) {
  const changes = signal(0);
  const child = signal<{ studentId: string } | null>(null);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'leo' })) } },
      {
        provide: SessionStore,
        useValue: { view: () => more.view ?? Role.ROLE_SCHOOL_ADMIN, me: () => null, features: () => ['health'] },
      },
      { provide: StepUp, useValue: { run: more.run ?? ((command: () => Promise<unknown>) => command()) } },
    ],
  });
  const useValue = { changes, child, choose: () => Promise.resolve(), ...api };
  const own = component === (DiagnosisPage as unknown) ? DiagnosisCard : component;
  TestBed.overrideComponent(own as Type<unknown>, { set: { providers: [{ provide: DiagnosesApi, useValue }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('health', healthDictionary);
  await i18n.register('lists', listsDictionary);
  await i18n.register('people', peopleDictionary);
  await i18n.register('settings', settingsDictionary);
  const fixture = TestBed.createComponent(component);
  if (component === (DiagnosisCard as unknown)) {
    fixture.componentRef.setInput('studentId', 'leo');
    fixture.componentRef.setInput('family', !!more.family);
  }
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
    changes,
    child,
    settle,
    all,
    page: fixture.componentInstance,
    text: (id: string) => all(id).map((e) => e.textContent?.trim() ?? ''),
    click: async (id: string, i = 0) => {
      all(id)[i]!.click();
      await settle();
    },
    type: (id: string, text: string) => field(id, (e) => (e.value = text), 'input'),
    choose: (id: string, value: string) => field(id, (e) => (e.value = value), 'change'),
    send: (name: string) => {
      const files = new DataTransfer();
      files.items.add(new File(['%PDF-'], name));
      return field('diagnosis.upload', (e) => (e.files = files.files), 'change');
    },
    input: async (id: string) => {
      fixture.componentRef.setInput('studentId', id);
      await settle();
    },
  };
}

beforeEach(() => vi.spyOn(console, 'warn').mockImplementation(() => undefined));

const AT = new Date('2027-01-11T08:00:00+01:00');
const answer = (more: Partial<GetDiagnosisResponse> = {}) =>
  GetDiagnosisResponse.fromPartial({
    student: { id: 'leo', firstName: 'Leo', lastName: 'Keller' },
    text: { text: 'Legasthenie' },
    rowVersion: 3n,
    changedAt: AT,
    changedByName: 'Andrea Brunner',
    canChange: true,
    canUpload: true,
    ...more,
  });
const document = (more: object = {}) => ({
  id: 'd1',
  name: 'Bericht.pdf',
  contentType: 'application/pdf',
  size: 2_400_000n,
  uploadedAt: AT,
  uploadedByName: 'Mirjam Keller',
  canOpen: true,
  canDelete: true,
  own: false,
  unreadable: false,
  checkedAt: undefined,
  ...more,
});

describe('Diagnosen eines Kindes', () => {
  it('keeps what is typed when somebody else saves, and opens on the new state only at a click', async () => {
    let now = answer();
    const saves: { rowVersion: bigint; text: string; idempotencyKey: string }[] = [];
    const p = await render(DiagnosisCard, {
      get: () => Promise.resolve(now),
      save: (r: (typeof saves)[0]) => {
        saves.push(r);
        return r.rowVersion === now.rowVersion
          ? Promise.resolve({ rowVersion: 5n, textChanged: true, guardiansTold: false })
          : refused(GrpcStatus.ABORTED, 'stale');
      },
    });
    expect(p.text('diagnosis.meta')).toEqual(['Geändert am 11.01.2027 von Andrea Brunner']);
    await p.click('diagnosis.edit');
    expect(p.page.typed()).toBe(false);
    await p.type('diagnosis.text', 'Von mir');
    now = answer({ rowVersion: 4n, text: { text: 'Von Karin', unreadable: false, givenUp: false } });
    p.child.set({ studentId: 'leo' });
    await p.settle();
    expect((p.all('diagnosis.text')[0] as HTMLTextAreaElement).value).toBe('Von mir');
    await p.click('diagnosis.save');
    await p.click('diagnosis.save');
    expect(saves.map((s) => s.idempotencyKey)[0]).toBe(saves[1]!.idempotencyKey);
    expect(p.page.typed()).toBe(true);
    p.all('settings.reload')[0]?.click();
    [...(p.all('diagnosis.failed')[0]?.parentElement?.querySelectorAll('button') ?? [])].at(-1)?.click();
    await p.settle();
    expect((p.all('diagnosis.text')[0] as HTMLTextAreaElement).value).toBe('Von Karin');
    await p.type('diagnosis.text', 'Beides');
    await p.click('diagnosis.save');
    expect(saves.at(-1)).toMatchObject({ rowVersion: 4n, text: 'Beides' });
    expect(p.text('diagnosis.saved')).toEqual(['Gespeichert.']);
  });

  it('offers no edit over a text that does not open, and says so of a document', async () => {
    const closed = { text: '', unreadable: true, givenUp: false };
    const p = await render(DiagnosisCard, {
      get: () =>
        Promise.resolve(
          answer({ text: closed, documents: [document({ name: '', canOpen: false, unreadable: true })] }),
        ),
    });
    expect(p.all('diagnosis.unreadable')).toHaveLength(1);
    expect(p.all('diagnosis.edit')).toHaveLength(0);
    expect(p.text('diagnosis.document.name')).toEqual(['Dokument']);
    expect(p.all('diagnosis.document.unreadable')).toHaveLength(1);
  });

  it('shows only the newest answer, and nothing of the child before', async () => {
    const waiting: ((a: GetDiagnosisResponse) => void)[] = [];
    const p = await render(DiagnosisCard, { get: () => new Promise((r) => waiting.push(r)) });
    await p.input('nora');
    waiting[1]!(answer({ text: { text: 'Norah', unreadable: false, givenUp: false } }));
    await p.settle();
    waiting[0]!(answer());
    await p.settle();
    expect(p.text('diagnosis.shown')).toEqual(['Norah']);
  });

  it('closes for whoever may not read any more, and stays shut without the second factor', async () => {
    let get: () => Promise<unknown> = () => Promise.resolve(answer());
    const p = await render(DiagnosisCard, { get: () => get() });
    get = NO_FACTOR;
    p.child.set({ studentId: '' });
    await p.settle();
    expect(p.all('diagnosis.shut')).toHaveLength(1);
    get = () => refused(GrpcStatus.PERMISSION_DENIED, 'student');
    await p.click('diagnosis.show');
    expect(p.all('diagnosis.denied')).toHaveLength(1);
    get = () => refused(GrpcStatus.UNAVAILABLE, 'x');
    p.child.set({ studentId: 'leo' });
    await p.settle();
    get = () => Promise.resolve(answer({ leftOn: { year: 2027, month: 7, day: 2 } }));
    p.child.set({ studentId: 'leo' });
    await p.settle();
    expect(p.text('diagnosis.left')).toEqual(['Letzter Schultag: 02.07.2027']);
  });

  it('sends, checks and deletes documents, and says why one was not taken', async () => {
    const done: string[] = [];
    let problem: unknown;
    const p = await render(DiagnosisCard, {
      get: () => Promise.resolve(answer({ documents: [document()] })),
      upload: (_: string, f: File) =>
        problem ? Promise.reject(problem) : Promise.resolve(done.push(`send ${f.name}`)),
      check: (_k: string, _s: string, id: string) => Promise.resolve(done.push(`check ${id}`)),
      remove: (_k: string, _s: string, id: string) =>
        problem ? Promise.reject(problem) : Promise.resolve(done.push(`remove ${id}`)),
      open: () => refused(GrpcStatus.FAILED_PRECONDITION, 'unreadable'),
    });
    expect(p.text('diagnosis.document.meta')).toEqual(['11.01.2027 von Mirjam Keller, 2.3 MB']);
    await p.send('a.pdf');
    await p.click('diagnosis.document.check');
    await p.click('diagnosis.document.delete');
    await p.click('diagnosis.document.keep');
    expect(p.all('diagnosis.document.sure')).toHaveLength(0);
    await p.click('diagnosis.document.delete');
    await p.click('diagnosis.document.gone');
    expect(done).toEqual(['send a.pdf', 'check d1', 'remove d1']);
    for (const [why, text] of [
      ['type', 'PDF oder einem Foto'],
      ['size', 'zu gross'],
      ['too_many', 'sehr viele Dokumente'],
      ['other', 'nicht angekommen'],
    ] as const) {
      problem = new DocumentRefused(why);
      await p.send('b.pdf');
      expect(p.text('diagnosis.documents.failed')[0]).toContain(text);
    }
    problem = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'checked');
    await p.click('diagnosis.document.delete');
    await p.click('diagnosis.document.gone');
    expect(p.text('diagnosis.documents.failed')[0]).toContain('schon geprüft');
    await p.click('diagnosis.document.open');
    expect(p.text('diagnosis.documents.failed')[0]).toContain('nicht öffnen');
  });

  it('puts the tick back when the consent was not kept, and says who gave it', async () => {
    let d = answer({ canAgree: true, canChange: false });
    let agree: () => Promise<void> = () => refused(GrpcStatus.UNAVAILABLE, 'x');
    const p = await render(DiagnosisCard, { get: () => Promise.resolve(d), agree: () => agree() }, { family: true });
    const box = () => p.all('diagnosis.agree')[0] as HTMLInputElement;
    await p.click('diagnosis.agree');
    expect([box().checked, p.all('diagnosis.agree.failed').length]).toEqual([false, 1]);
    agree = () => {
      d = answer({ canAgree: true, canChange: false, teamReads: true, consentAt: AT });
      return Promise.resolve();
    };
    await p.click('diagnosis.agree');
    expect([box().checked, p.text('diagnosis.agree.meta')[0]]).toEqual([
      true,
      'Zugestimmt am 11.01.2027. Du kannst die Zustimmung jederzeit zurückziehen.',
    ]);
    d = answer({ canAgree: true, consentAt: AT, consentByName: 'Reto Wyss' });
    p.child.set({ studentId: 'leo' });
    await p.settle();
    expect(p.text('diagnosis.agree.meta')[0]).toContain('Zurückgezogen am 11.01.2027 von Reto Wyss');
  });

  it('asks on its page before typed text is lost', async () => {
    const p = await render(DiagnosisPage, { get: () => Promise.resolve(answer()) });
    expect(p.text('diagnosis.child')).toEqual(['Leo Keller']);
    expect(p.page.mayLeave()).toBe(true);
    await p.click('diagnosis.edit');
    await p.type('diagnosis.text', 'neu');
    const leaving = p.page.mayLeave();
    await p.settle();
    await p.click('shell.leave.go');
    await expect(leaving).resolves.toBe(true);
    expect(p.all('diagnosis.text')).toHaveLength(0);
  });

  it('writes a size in the language of the reader', () => {
    expect([sizeOf('de-CH', 10n), sizeOf('fr-CH', 1_300_000n)]).toEqual(['1 KB', '1,2 MB']);
  });
});

describe('Liste der Diagnosen', () => {
  const row = (id: string, firstName: string, more: object = {}) =>
    DiagnosisRow.fromPartial({
      student: { id, firstName, lastName: 'Keller', className: id },
      classId: id,
      levelId: 'l1',
      hasText: true,
      text: { text: `Text ${id}` },
      ...more,
    });
  const list = () => ({
    head: ListHead.fromPartial({}),
    children: [
      row('a', 'Leo', { documentsHandedIn: true, documentCount: 1 }),
      row('b', 'Norah', { waiting: 2, documentCount: 2 }),
      row('c', 'Finn', { hasText: false, text: undefined, waiting: 1 }),
      row('d', 'Mia', { leftOn: { year: 2026, month: 7, day: 3 } }),
    ],
    without: ['Mael Wyss'],
  });

  it('filters, searches in the texts and prints what is shown', async () => {
    vi.spyOn(URL, 'createObjectURL').mockReturnValue('blob:x');
    const prints: unknown[] = [];
    let ok = true;
    const p = await render(DiagnosesPage, {
      list: () => Promise.resolve(list()),
      print: (r: unknown) => {
        prints.push(r);
        return ok
          ? Promise.resolve({ data: new Uint8Array(), contentType: 'application/pdf', fileName: 'x.pdf' })
          : refused(GrpcStatus.INTERNAL, 'internal');
      },
    });
    expect(p.text('diagnoses.name')).toEqual(['Leo Keller', 'Norah Keller']);
    expect(p.all('diagnoses.waiting.child')).toHaveLength(2);
    expect(p.text('diagnoses.without')[0]).toContain('Mael Wyss');
    expect(p.text('diagnoses.documents')).toEqual(['1 Dokument abgelegt', '2 Dokumente abgelegt']);
    await p.type('diagnoses.search', 'text B');
    expect(p.text('diagnoses.name')).toEqual(['Norah Keller']);
    await p.click('diagnoses.pdf');
    expect(prints).toEqual([{ siteId: '', levelId: '', studentIds: ['b'], search: { text: 'text B', ids: [] } }]);
    ok = false;
    await p.click('diagnoses.pdf');
    expect(p.all('diagnoses.notPrinted')).toHaveLength(1);
    await p.type('diagnoses.search', 'nichts');
    await p.click('search.clear');
    await p.choose('diagnoses.class', 'a');
    expect(p.text('diagnoses.name')).toEqual(['Leo Keller']);
    await p.click('diagnoses.missing');
    expect(p.all('diagnoses.empty')).toHaveLength(1);
    await p.click('diagnoses.left');
    expect(p.text('diagnoses.name')).toEqual(['Mia Keller']);
    expect(p.all('diagnoses.pdf')).toHaveLength(0);
  });

  it('gives nobody but the school admin the paper and those who left', async () => {
    const p = await render(DiagnosesPage, { list: () => Promise.resolve(list()) }, { view: Role.ROLE_SECRETARY });
    expect([p.all('diagnoses.pdf').length, p.all('diagnoses.left').length]).toEqual([0, 0]);
  });

  it('asks once, stays shut when she closes the question, and says when it is out of date', async () => {
    let factor = false;
    let answers: () => Promise<unknown> = () => Promise.resolve(list());
    const run = (command: () => Promise<unknown>) => (factor ? command() : Promise.reject(new StepUpCancelled()));
    const p = await render(DiagnosesPage, { list: () => answers() }, { run });
    expect(p.all('diagnoses.shut')).toHaveLength(1);
    factor = true;
    await p.click('diagnoses.open');
    expect(p.all('diagnoses.child')).toHaveLength(2);
    answers = NO_FACTOR;
    p.changes.set(1);
    await p.settle();
    expect(p.all('diagnoses.old')).toHaveLength(1);
    answers = () => refused(GrpcStatus.UNAVAILABLE, 'x');
    await p.click('diagnoses.reload');
    expect(p.all('diagnoses.failed')).toHaveLength(1);
  });
});

describe('Einstellungen der Diagnosen', () => {
  it('takes a whole number of years or none, and keeps what is typed over a newer state', async () => {
    const saves: { retentionYears: number }[] = [];
    let ok = false;
    const p = await render(DiagnosisSettings, {
      settings: () => Promise.resolve(GetDiagnosisSettingsResponse.fromPartial({ retentionYears: 5, rowVersion: 2n })),
      saveSettings: (r: (typeof saves)[0]) => {
        saves.push(r);
        return ok ? Promise.resolve(AT) : refused(GrpcStatus.ABORTED, 'stale');
      },
    });
    expect(p.text('settings.diagnoses.years.value')).toEqual(['5']);
    await p.click('settings.diagnoses.edit');
    await p.type('settings.diagnoses.years', '0');
    await p.click('settings.diagnoses.save');
    expect([p.text('settings.diagnoses.failed')[0]?.includes('1 bis 50'), saves.length]).toEqual([true, 0]);
    await p.type('settings.diagnoses.years', '');
    await p.click('settings.diagnoses.save');
    expect(saves[0]).toMatchObject({ retentionYears: 0 });
    expect(p.all('settings.diagnoses.years')).toHaveLength(1);
    ok = true;
    await p.click('settings.diagnoses.save');
    expect(p.all('settings.diagnoses.years')).toHaveLength(0);
  });

  it('stands in the audit trail in words', async () => {
    const p = await render(DiagnosisSettings, { settings: () => refused(GrpcStatus.INTERNAL, 'internal') });
    const said = (action: string, before: string, after: string) =>
      emergencyListChange(p.i18n, { action, before, after });
    expect(said('DIAGNOSIS_SETTINGS_CHANGED', '0', '5')).toBe('nichts löschen → löschen nach 5 Jahren');
    expect(said('DIAGNOSES_PRINTED', '', '{"level":"Oberstufe","children":2}')).toBe(
      'Diagnosen gedruckt · Oberstufe · 2 Kinder',
    );
  });
});

describe('DiagnosesApi', () => {
  it('sends the name of a file in a header, renews a session once, and passes the refusal on', async () => {
    const answers: Response[] = [];
    const asked: [string, RequestInit][] = [];
    TestBed.configureTestingModule({
      providers: [
        DiagnosesApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}) } },
        {
          provide: PageOwner,
          useValue: {
            fetch: (path: string, init: RequestInit) => {
              asked.push([path, init]);
              return Promise.resolve(answers.shift());
            },
          },
        },
      ],
    });
    const api = TestBed.inject(DiagnosesApi);
    const file = new File(['%PDF-'], 'Abklärung Leo.pdf');
    answers.push(
      new Response(null, { status: 401 }),
      new Response(null, { status: 204 }),
      new Response(null, { status: 204 }),
    );
    await api.upload('leo', file);
    expect(asked.map(([path]) => path)).toEqual([
      '/api/health/documents?student=leo',
      '/auth/refresh',
      '/api/health/documents?student=leo',
    ]);
    expect(asked[0]![1].headers).toEqual({ 'X-File-Name': 'Abkl%C3%A4rung%20Leo.pdf' });
    const no = (status: number, error: string) => answers.push(Response.json({ error }, { status }));
    no(403, 'step_up_required');
    await expect(api.upload('leo', file)).rejects.toBeInstanceOf(AuthError);
    no(415, 'type');
    await expect(api.upload('leo', file)).rejects.toMatchObject({ problem: 'type' });
    no(500, 'internal');
    await expect(api.upload('leo', file)).rejects.toMatchObject({ problem: 'other' });
    Object.defineProperty(file, 'size', { value: MAX_DOCUMENT_BYTES + 1 });
    await expect(api.upload('leo', file)).rejects.toMatchObject({ problem: 'size' });
  });
});
