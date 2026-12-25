import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { BehaviorSubject, Subject } from 'rxjs';
import {
  GetThreadFormResponse,
  GetThreadResponse,
  ListThreadsResponse,
  RecipientKind,
  TeacherPart,
  ThreadClosed,
} from '../../../gen/schulkern/comm/v1/messages';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { shellDictionary } from '../../core/shell/shell.i18n';
import { commDictionary } from './comm.i18n';
import { FileRefused, Files } from './files';
import { laterText, parseQuiet, quietText, sideName } from './message-labels';
import { MessagesApi } from './messages.api';
import { MessagesPage } from './messages.page';
import { NewMessagePage } from './new-message.page';
import { PhoneApi } from './phone.api';
import { QuietCard } from './quiet-card';
import { ThreadPage } from './thread.page';
import { tabsOf } from './view';

// The messages (slice 8A.3) around a transport the test answers: what the journeys do not reach, above all answers that come late or not at all.

/** One call the page made, answered when the test says so. */
interface Call {
  method: string;
  request: Record<string, unknown>;
  answer: Subject<unknown>;
}

const today = { year: 2026, month: 9, day: 22 };
const el = (f: ComponentFixture<unknown>, e2e: string) =>
  (f.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${e2e}"]`);
const words = (f: ComponentFixture<unknown>, e2e: string) => el(f, e2e)?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const box = (f: ComponentFixture<unknown>, e2e = 'messages.text') => el(f, e2e) as HTMLTextAreaElement;

function type(f: ComponentFixture<unknown>, text: string, e2e = 'messages.text'): void {
  box(f, e2e).value = text;
  box(f, e2e).dispatchEvent(new Event('input'));
}

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 4; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
}

const thread = (id: string, text: string, more: object = {}) =>
  GetThreadResponse.fromPartial({
    thread: {
      id,
      topic: `Thema ${id}`,
      child: 'Mael',
      with: 'Lukas Meier',
      withKind: RecipientKind.RECIPIENT_KIND_TEACHER,
    },
    messages: [{ id: `m-${id}`, own: true, text, at: new Date('2026-09-22T18:15:00Z') }],
    recipient: { kind: RecipientKind.RECIPIENT_KIND_TEACHER, name: 'Lukas Meier' },
    attachmentTypes: ['application/pdf'],
    attachmentMaxMb: 10,
    ...more,
  });

describe('messages', () => {
  let calls: Call[];
  let params: BehaviorSubject<Map<string, string>>;
  const view = signal(Role.ROLE_GUARDIAN);
  const upload = vi.fn();

  const open = (method: string) => calls.filter((c) => c.method === method);
  const last = (method: string) => open(method).at(-1)!;
  const go = (id: string) => params.next(new Map([['id', id]]));
  const reply = (c: Call, value: unknown) => {
    c.answer.next(value);
    c.answer.complete();
  };

  beforeEach(async () => {
    calls = [];
    params = new BehaviorSubject(new Map([['id', 'a']]));
    view.set(Role.ROLE_GUARDIAN);
    upload.mockReset();
    const transport = {
      request: (_: unknown, m: { name: string }, request: Record<string, unknown>) => {
        const answer = new Subject<unknown>();
        calls.push({ method: m.name, request, answer });
        return answer;
      },
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        MessagesApi,
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        {
          provide: ActivatedRoute,
          useValue: { paramMap: params, snapshot: { queryParamMap: convertToParamMap({}) } },
        },
        {
          provide: SessionStore,
          useValue: { view, me: signal({ userId: 'u', today }), features: signal(['comm']) },
        },
        { provide: Files, useValue: { upload } },
        { provide: PhoneApi, useValue: { changes: signal(0), list: () => Promise.resolve({ offered: false }) } },
      ],
    });
    await TestBed.inject(I18n).register('shell', shellDictionary);
    await TestBed.inject(I18n).register('comm', commDictionary);
  });

  it("calls the office and finance by the school's own names of these roles", () => {
    const i18n = TestBed.inject(I18n);
    const both = () =>
      [RecipientKind.RECIPIENT_KIND_OFFICE, RecipientKind.RECIPIENT_KIND_FINANCE].map((k) => sideName(i18n, k, ''));
    expect(both()).toEqual(['Sekretariat', 'Finanzen']);
    i18n.setRoleNames([
      { role: 'SECRETARY', name: 'Empfang' },
      { role: 'FINANCE_ADMIN', name: 'Kasse' },
    ]);
    expect(both()).toEqual(['Empfang', 'Kasse']);
  });

  it('keeps what is typed in its conversation, and shows no other one under an address', async () => {
    const f = TestBed.createComponent(ThreadPage);
    await settle(f);
    reply(last('GetThread'), thread('a', 'Turnzeug'));
    await settle(f);
    type(f, 'Es ist blau');
    go('b');
    await settle(f);
    expect(words(f, 'thread.message')).toBe('');
    const toB = last('GetThread');
    go('a');
    await settle(f);
    const toA = last('GetThread');
    reply(toA, thread('a', 'Turnzeug'));
    // The answer about the other conversation comes last.
    reply(toB, thread('b', 'Adresse'));
    await settle(f);
    expect(words(f, 'thread.topic')).toBe('Thema a');
    expect(box(f).value).toBe('Es ist blau');
  });

  it('sends a text once however often it is clicked after a lost answer, and keeps it until then', async () => {
    const f = TestBed.createComponent(ThreadPage);
    await settle(f);
    reply(last('GetThread'), thread('a', 'x'));
    await settle(f);
    el(f, 'messages.send')!.click();
    await settle(f);
    expect(open('SendMessage')).toHaveLength(0);
    expect((f.nativeElement as HTMLElement).textContent).toContain('Bitte schreib eine Nachricht');
    type(f, 'Es ist blau');
    await settle(f);
    el(f, 'messages.send')!.click();
    el(f, 'messages.send')!.click();
    await settle(f);
    expect(open('SendMessage')).toHaveLength(1);
    last('SendMessage').answer.error(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'));
    await settle(f);
    expect(words(f, 'messages.error')).toContain('Sie wird nur einmal verschickt.');
    expect(box(f).value).toBe('Es ist blau');
    el(f, 'messages.send')!.click();
    await settle(f);
    const [first, second] = open('SendMessage');
    expect(second!.request['idempotencyKey']).toBe(first!.request['idempotencyKey']);
    // While it is on its way she opens another conversation and types there.
    go('b');
    await settle(f);
    reply(last('GetThread'), thread('b', 'y'));
    await settle(f);
    type(f, 'Etwas anderes');
    reply(second!, { messageId: 'm2' });
    await settle(f);
    expect(box(f).value).toBe('Etwas anderes');
    go('a');
    await settle(f);
    reply(last('GetThread'), thread('a', 'x'));
    await settle(f);
    expect(box(f).value).toBe('');
  });

  it('says that a conversation is not hers any more, and what a failed load is', async () => {
    const f = TestBed.createComponent(ThreadPage);
    await settle(f);
    reply(last('GetThread'), thread('a', 'x', { thread: { id: 'a', topic: 'T', with: 'L', unread: true } }));
    await settle(f);
    expect(last('MarkThreadRead').request['messageId']).toBe('m-a');
    last('MarkThreadRead').answer.complete();
    TestBed.inject(MessagesApi).reload();
    await settle(f);
    last('GetThread').answer.error(new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'));
    await settle(f);
    expect(el(f, 'thread.failed')).not.toBeNull();
    expect(el(f, 'thread.message')).not.toBeNull();
    TestBed.inject(MessagesApi).reload();
    await settle(f);
    last('GetThread').answer.error(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'thread'));
    await settle(f);
    expect(words(f, 'thread.gone')).toContain('Dieses Gespräch gibt es für dich nicht.');
    expect(el(f, 'thread.message')).toBeNull();
  });

  it('names everybody a message has not reached yet, and who reads now', async () => {
    const f = TestBed.createComponent(ThreadPage);
    await settle(f);
    const message = {
      id: 'm',
      own: true,
      text: 'x',
      at: new Date('2026-09-22T18:15:00Z'),
      waiting: [
        { name: 'Ruth Ammann', until: new Date('2026-09-23T05:30:00Z') },
        { name: 'Lukas Meier', until: new Date('2026-09-22T19:00:00Z'), away: true },
      ],
    };
    reply(
      last('GetThread'),
      thread('a', 'x', {
        messages: [message],
        formerTeacher: 'Petra Lang',
        readsAlong: [{ name: 'Ruth Ammann', deputy: 'Petra Lang' }],
        earlierOnly: 'Lukas Meier',
      }),
    );
    await settle(f);
    const held = [...(f.nativeElement as HTMLElement).querySelectorAll('[data-e2e="thread.message.held"]')];
    expect(held.map((e) => e.textContent!.trim())).toEqual([
      'Gespeichert – wird Ruth Ammann morgen um 07:30 zugestellt (Ruhezeit)',
      'Gespeichert – Lukas Meier erhält sie heute um 21:00 (bis dann abwesend)',
    ]);
    expect(words(f, 'thread.former')).toBe(
      'Petra Lang ist nicht mehr zuständig und liest hier nicht mehr. Es lesen jetzt: Lukas Meier, Ruth Ammann, vertreten durch Petra Lang.',
    );
    expect(words(f, 'thread.earlierOnly')).toBe('Frühere Nachrichten sieht nur Lukas Meier.');
    expect(el(f, 'thread.log')!.getAttribute('role')).toBe('log');
    // Opening it settles its notices, also when nothing is new.
    expect(open('MarkThreadRead')).toHaveLength(1);
    view.set(Role.ROLE_STUDENT_OS);
    await settle(f);
    reply(last('GetThread'), thread('a', 'x', { closed: ThreadClosed.THREAD_CLOSED_TEACHER }));
    await settle(f);
    expect(words(f, 'thread.closed')).toContain('für dich nicht mehr zuständig');
  });

  it('keeps a typed text that nobody would read, without a way to send it', async () => {
    const f = TestBed.createComponent(ThreadPage);
    await settle(f);
    reply(last('GetThread'), thread('a', 'x'));
    await settle(f);
    type(f, 'Noch etwas');
    TestBed.inject(MessagesApi).reload();
    await settle(f);
    reply(last('GetThread'), thread('a', 'x', { closed: ThreadClosed.THREAD_CLOSED_TEACHER }));
    await settle(f);
    expect(words(f, 'thread.closed')).toContain('nicht mehr zuständig');
    expect(box(f).value).toBe('Noch etwas');
    expect((el(f, 'messages.send') as HTMLButtonElement).disabled).toBe(true);
  });

  it('refuses a file that is too large before it is sent, and one the server refuses', async () => {
    const f = TestBed.createComponent(ThreadPage);
    await settle(f);
    reply(last('GetThread'), thread('a', 'x'));
    await settle(f);
    const pick = async (file: File) => {
      const input = el(f, 'messages.upload') as HTMLInputElement;
      Object.defineProperty(input, 'files', { value: [file], configurable: true });
      input.dispatchEvent(new Event('change'));
      await settle(f);
    };
    const large = new File(['x'], 'gross.pdf', { type: 'application/pdf' });
    Object.defineProperty(large, 'size', { value: 11 << 20 });
    await pick(large);
    expect(words(f, 'messages.error')).toBe('gross.pdf: Diese Datei ist zu gross. Erlaubt sind PDF bis 10 MB.');
    expect(upload).not.toHaveBeenCalled();
    upload.mockRejectedValueOnce(new FileRefused('type'));
    await pick(new File(['x'], 'a.exe'));
    expect(words(f, 'messages.error')).toContain('a.exe: Diese Datei ist nicht erlaubt.');
    upload.mockResolvedValueOnce({ id: 'f', name: 'a.pdf', contentType: 'application/pdf', size: 2048n });
    await pick(new File(['x'], 'a.pdf'));
    expect(words(f, 'messages.file')).toContain('a.pdf');
    type(f, 'Hier');
    await settle(f);
    el(f, 'messages.send')!.click();
    await settle(f);
    expect(last('SendMessage').request['attachmentIds']).toEqual(['f']);
  });

  it('writes a new message: the choice stays when the form is read again, and another child asks anew', async () => {
    let f = TestBed.createComponent(NewMessagePage);
    vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
    await settle(f);
    const form = (studentId: string, until?: Date) =>
      GetThreadFormResponse.fromPartial({
        students: [
          { id: 'leo', name: 'Leo Keller', className: '3./4. Klasse' },
          { id: 'nora', name: 'Norah Keller' },
        ],
        studentId,
        recipients: [
          {
            kind: RecipientKind.RECIPIENT_KIND_TEACHER,
            userId: 'l',
            name: 'Lukas Meier',
            parts: [TeacherPart.TEACHER_PART_CLASS],
            quietUntil: until,
          },
          {
            kind: RecipientKind.RECIPIENT_KIND_TEACHER,
            userId: 'r',
            name: 'Ruth Ammann',
            parts: [TeacherPart.TEACHER_PART_SUBJECT],
          },
          {
            kind: RecipientKind.RECIPIENT_KIND_DUTY,
            duty: 'care:1',
            name: 'Hort',
            dutyUntil: new Date('2026-09-22T16:30:00Z'),
            onDuty: ['Claudia Schmid'],
          },
          { kind: RecipientKind.RECIPIENT_KIND_OFFICE },
        ],
        attachmentTypes: ['application/pdf'],
        attachmentMaxMb: 10,
      });
    reply(last('GetThreadForm'), form('leo', new Date('2026-09-23T05:30:00Z')));
    await settle(f);
    reply(last('GetThreadForm'), form('leo', new Date('2026-09-23T05:30:00Z')));
    await settle(f);
    const choose = async (e2e: string, label: string) => {
      const select = el(f, e2e) as HTMLSelectElement;
      select.value = [...select.options].find((o) => o.textContent!.includes(label))!.value;
      select.dispatchEvent(new Event('change'));
      await settle(f);
    };
    el(f, 'messages.send')!.click();
    await settle(f);
    expect((f.nativeElement as HTMLElement).textContent).toContain('Bitte wähle, wer die Nachricht bekommt.');
    await choose('messages.form.to', 'Hort');
    expect(words(f, 'messages.form.urgent')).toBe(
      'Dringend. Die Nachricht geht sofort an Claudia Schmid, im Dienst bis 18:30. Im Notfall ruf an.',
    );
    expect(el(f, 'messages.form.co')).toBeNull();
    await choose('messages.form.to', 'Lukas Meier');
    expect(words(f, 'messages.form.quiet')).toBe('Lukas Meier hat Ruhezeit und erhält die Nachricht morgen um 07:30.');
    await choose('messages.form.co', 'Ruth Ammann');
    type(f, 'Lesen', 'messages.form.topic');
    type(f, 'Hallo');
    TestBed.inject(MessagesApi).reload();
    await settle(f);
    reply(last('GetThreadForm'), form('leo'));
    await settle(f);
    expect(box(f, 'messages.form.topic').value).toBe('Lesen');
    (el(f, 'messages.form.admin') as HTMLInputElement).click();
    await settle(f);
    el(f, 'messages.send')!.click();
    await settle(f);
    expect(last('StartThread').request).toMatchObject({
      studentId: 'leo',
      coTeacherId: 'r',
      withAdmin: true,
      topic: 'Lesen',
      text: 'Hallo',
      recipient: { userId: 'l' },
    });
    last('StartThread').answer.error(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'recipient'));
    await settle(f);
    expect(words(f, 'messages.error')).toContain('nicht mehr schreiben');
    // She looks at the list and comes back: what she chose stands beside what she typed.
    f.destroy();
    const back = TestBed.createComponent(NewMessagePage);
    await settle(back);
    expect(last('GetThreadForm').request['studentId']).toBe('leo');
    reply(last('GetThreadForm'), form('leo'));
    await settle(back);
    const chosen = (e2e: string) => (el(back, e2e) as HTMLSelectElement).selectedOptions[0]!.textContent!.trim();
    expect(chosen('messages.form.to')).toContain('Lukas Meier');
    expect(chosen('messages.form.co')).toContain('Ruth Ammann');
    f = back;
    await choose('messages.form.child', 'Norah');
    expect(last('GetThreadForm').request['studentId']).toBe('nora');
    expect(el(f, 'messages.form.to')).toBeNull();
    expect(box(f).value).toBe('Hallo');
    // She may not write about this child any more: the page asks again without it, and the text stays.
    last('GetThreadForm').answer.error(new GrpcError(GrpcStatus.PERMISSION_DENIED, 'student'));
    await settle(f);
    expect(last('GetThreadForm').request['studentId']).toBe('');
    expect(el(f, 'messages.form.failed')).toBeNull();
    reply(last('GetThreadForm'), form('leo'));
    await settle(f);
    expect((el(f, 'messages.form.child') as HTMLSelectElement).value).toBe('leo');
    expect(box(f).value).toBe('Hallo');
  });

  it('lists the conversations of the view, and nothing of another one', async () => {
    const f = TestBed.createComponent(MessagesPage);
    await settle(f);
    const rows = (name: string) =>
      ListThreadsResponse.fromPartial({
        threads: [
          {
            id: 'a',
            topic: 'Lesen',
            child: 'Leo',
            with: name,
            withKind: RecipientKind.RECIPIENT_KIND_TEACHER,
            last: 'Hallo',
            lastOwn: true,
            at: new Date('2026-09-22T15:45:00Z'),
          },
          {
            id: 'b',
            topic: 'Adresse',
            child: 'Leo',
            withKind: RecipientKind.RECIPIENT_KIND_OFFICE,
            last: 'Ist geändert',
            lastAuthor: 'Andrea Brunner',
            at: new Date('2026-09-02T08:00:00Z'),
            unread: true,
            urgent: true,
          },
        ],
        more: true,
        duties: [{ name: 'Hort', dutyUntil: new Date('2026-09-22T16:30:00Z') }],
      });
    reply(last('ListThreads'), rows('Lukas Meier'));
    await settle(f);
    const text = words(f, 'messages.list');
    for (const part of [
      'Lukas Meier',
      'Du: Hallo',
      '17:45',
      'Sekretariat',
      'Andrea Brunner: Ist geändert',
      '02.09.2026',
      'Neu',
      'Dringend',
    ])
      expect(text).toContain(part);
    expect(words(f, 'messages.duty')).toContain('Du bist im Dienst: Hort, bis 18:30.');
    el(f, 'messages.more')!.click();
    await settle(f);
    expect(last('ListThreads').request['limit']).toBe(100);
    const late = last('ListThreads');
    view.set(Role.ROLE_TEACHER);
    await settle(f);
    reply(late, rows('Jemand'));
    await settle(f);
    expect(el(f, 'messages.list')).toBeNull();
    last('ListThreads').answer.error(new Error('gone'));
    await settle(f);
    expect(el(f, 'messages.failed')).not.toBeNull();
  });

  it('keeps the quiet hours somebody types while the page is read again, and tells an older tab', async () => {
    const f = TestBed.createComponent(QuietCard);
    // The card asks for the dictionary too; it is there when this one is.
    await TestBed.inject(I18n).register('shell', shellDictionary);
    await TestBed.inject(I18n).register('comm', commDictionary);
    await settle(f);
    const school = { from: '17:30', until: '07:30', weekend: true };
    reply(last('GetQuietHours'), { school, own: undefined, version: 0n });
    await settle(f);
    expect(words(f, 'account.quiet.hours')).toBe('Mo–Fr 17:30–07:30 und das ganze Wochenende');
    el(f, 'account.quiet.own')!.click();
    await settle(f);
    type(f, '18.30', 'account.quiet.from');
    const again = open('GetQuietHours').length;
    f.debugElement.injector.get(MessagesApi).reload();
    await settle(f);
    expect(open('GetQuietHours')).toHaveLength(again + 1);
    reply(last('GetQuietHours'), { school, own: { ...school, from: '20:00' }, version: 7n });
    await settle(f);
    expect(box(f, 'account.quiet.from').value).toBe('18.30');
    el(f, 'account.quiet.save')!.click();
    await settle(f);
    expect(last('SetQuietHours').request).toMatchObject({ version: 0n, own: { from: '18:30', until: '07:30' } });
    last('SetQuietHours').answer.error(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    await settle(f);
    expect(words(f, 'account.quiet.error')).toContain('Jemand anderes hat inzwischen gespeichert.');
    expect(box(f, 'account.quiet.from').value).toBe('18.30');
    el(f, 'account.quiet.cancel')!.click();
    await settle(f);
    el(f, 'account.quiet.school')!.click();
    await settle(f);
    expect(last('SetQuietHours').request).toMatchObject({ version: 7n, own: undefined });
    reply(last('SetQuietHours'), { quietHours: { school, own: undefined, version: 0n } });
    await settle(f);
    expect(words(f, 'account.quiet.said')).toBe('Gespeichert: Mo–Fr 17:30–07:30 und das ganze Wochenende.');
  });

  // A preposition before "tomorrow" is no sentence in every language: each case has a sentence of its own.
  it.each<['de-CH' | 'fr-CH' | 'it-CH' | 'en', string, string, string]>([
    ['de-CH', 'heute um 21:00', 'morgen um 07:30', 'am Montag, 28.09.2026, um 07:30'],
    ['fr-CH', 'aujourd’hui à 21:00', 'demain à 07:30', 'le lundi, 28.09.2026, à 07:30'],
    ['it-CH', 'oggi alle 21:00', 'domani alle 07:30', 'lunedì, 28.09.2026, alle 07:30'],
    ['en', 'today at 21:00', 'tomorrow at 07:30', 'on Monday, 28.09.2026, at 07:30'],
  ])('says when a message arrives in %s', async (locale, ...cases) => {
    const i18n = TestBed.inject(I18n);
    await i18n.use(locale);
    await i18n.register('comm', commDictionary);
    const texts = ['msg.quiet', 'msg.held', 'msg.held.away', 'msg.away.waits', 'msg.away.later'] as const;
    for (const text of texts) {
      ['2026-09-22T19:00:00Z', '2026-09-23T05:30:00Z', '2026-09-28T05:30:00Z'].forEach((iso, i) => {
        const names = { name: 'Lukas Meier', deputy: 'Ruth Ammann', last: '30.09.2026' };
        const got = laterText(i18n, text, new Date(iso), today, names);
        expect(got).toContain(` ${cases[i]!}`);
        expect(got).not.toMatch(/[{}]/);
        // "until on Monday", "jusqu’à le lundi", "fino a il", "bis am".
        expect(got).not.toMatch(/until (on|to)|jusqu’à (le|demain|aujourd)|fino a |bis (am|heute|morgen)/);
      });
    }
    await i18n.use('de-CH');
  });

  it('writes quiet hours as the school reads them', () => {
    const i18n = TestBed.inject(I18n);
    expect(quietText(i18n, { from: '18:00', until: '07:00', weekend: false })).toBe('Jeden Tag 18:00–07:00');
    expect(quietText(i18n, { from: '', until: '', weekend: true })).toBe('Nur das ganze Wochenende');
    expect(quietText(i18n, { from: '', until: '', weekend: false })).toBe('Keine Ruhezeit');
    expect(parseQuiet('7:30', '18.00', true)).toEqual({ from: '07:30', until: '18:00', weekend: true });
    expect(parseQuiet(' ', '', false)).toEqual({ from: '', until: '', weekend: false });
    for (const [a, b] of [
      ['17:30', ''],
      ['24:00', '07:00'],
      ['7', '8'],
      ['18:00', '18:00'],
    ])
      expect(parseQuiet(a!, b!, true)).toBeUndefined();
  });

  it('gives the care the conferences and no messages', () => {
    expect(tabsOf(Role.ROLE_CARE_STAFF).map((t) => t.path)).toEqual(['conferences']);
  });
});
