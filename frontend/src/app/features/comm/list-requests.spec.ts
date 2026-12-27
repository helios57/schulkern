import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of, throwError } from 'rxjs';
import { vi } from 'vitest';
import { GetListQuestionsResponse, ListRequest } from '../../../gen/schulkern/comm/v1/list_requests';
import { ChildFieldKind } from '../../../gen/schulkern/core/v1/family_form';
import { StepUp } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { EventStream } from '../../core/rpc/events';
import { commDictionary } from './comm.i18n';
import { ListQuestionsCard } from './list-questions-card';
import { ListRequestCard } from './list-request-card';

// The two cards of the questions of a list (slice 9B.22): what they send, and what they say.

type Answer = (request: Record<string, never>) => unknown;
const day = (d: number) => ({ year: 2027, month: 1, day: d });
const refuse = (code: GrpcStatus, message: string) => () => {
  throw new GrpcError(code, message);
};

/** `there` is what stands on the card once its texts have loaded. */
async function render<T>(
  card: new () => T,
  inputs: Record<string, string>,
  answers: Record<string, Answer>,
  there = '',
) {
  const calls: [string, Record<string, unknown>][] = [];
  const events = new Subject<unknown>();
  const request = (_: unknown, method: { name: string }, r: Record<string, never>) => {
    calls.push([method.name, r]);
    try {
      return of(answers[method.name]?.(r) ?? {});
    } catch (error) {
      return throwError(() => error);
    }
  };
  TestBed.configureTestingModule({
    providers: [
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
      { provide: EventStream, useValue: { of: () => events, snapshots: new Subject() } },
      { provide: StepUp, useValue: { run: (command: () => Promise<unknown>) => command() } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('comm', commDictionary);
  const fixture = TestBed.createComponent(card);
  for (const [name, value] of Object.entries(inputs)) fixture.componentRef.setInput(name, value);
  const el: HTMLElement = fixture.nativeElement;
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const every = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  if (there) await vi.waitFor(() => expect(every(there)).toHaveLength(1));
  return {
    calls,
    events,
    settle,
    every,
    sent: (name: string) => calls.filter((c) => c[0] === name).map((c) => c[1]),
    text: (id: string) => every(id).map((e) => e.textContent?.replace(/\s+/g, ' ').trim() ?? ''),
    click: async (id: string) => {
      every(id)[0]!.click();
      await settle();
    },
    type: async (id: string, value: string) => {
      const input = every(id)[0] as HTMLInputElement;
      input.value = value;
      input.dispatchEvent(new Event('input'));
      await settle();
    },
  };
}

beforeEach(() => {
  vi.spyOn(console, 'warn').mockImplementation(() => undefined);
});

describe('Eltern fragen', () => {
  const list = { listId: 'fest', siteId: '', levelId: '', openingId: 'page' };
  const none = { maySend: true, families: 10, missing: 10, hintDays: 3, withoutAccess: ['Petra Gerber'] };
  const out = { ...none, announcementId: 'a', version: 1n, missing: 4, answerUntil: day(13), sentAt: new Date(0) };
  const card = (request: () => object, more: Record<string, Answer> = {}, there = 'comm.request') =>
    render(
      ListRequestCard,
      list,
      {
        GetListRequest: () => ({ request: ListRequest.fromPartial(request()) }),
        SendListRequest: () => ({ request: ListRequest.fromPartial(out) }),
        ExtendListRequest: () => ({ request: ListRequest.fromPartial({ ...out, families: 11 }) }),
        ...more,
      },
      there,
    );

  it('says whom it reaches, and sends with a last day alone', async () => {
    const p = await card(() => none);
    expect(p.text('comm.request.reach')).toEqual(['Die Frage geht an 10 Familien.']);
    expect(p.text('comm.request.withoutAccess')[0]).toContain('Petra Gerber');
    await p.click('comm.request.send');
    expect(p.every('comm.request.problem')).toHaveLength(1);
    await p.type('comm.request.day', '13.01.2027');
    await p.type('comm.request.hint', '99');
    await p.click('comm.request.send');
    expect(p.text('comm.request.problem')).toEqual(['Gib 0 bis 30 Tage an.']);
    expect(p.sent('SendListRequest')).toHaveLength(0);
    await p.type('comm.request.hint', '5');
    await p.click('comm.request.send');
    expect(p.sent('SendListRequest')).toMatchObject([
      { listId: 'fest', openingId: 'page', answerUntil: day(13), hintDays: 5 },
    ]);
    expect(p.text('comm.request.done')).toEqual(['Die Eltern sind gefragt.']);
    expect(p.text('comm.request.count')).toEqual(['6 von 10 Familien']);
  });

  it('reminds, moves the last day, adds a new family and takes the questions back', async () => {
    let now: object = { ...out, newChildren: ['Milan Kovac'] };
    const p = await card(() => now, { RemindUnread: () => ({ reminded: 4 }) });
    expect(p.text('comm.request.new')[0]).toContain('Milan Kovac');
    await p.click('comm.request.extend');
    expect(p.text('comm.request.count')).toEqual(['7 von 11 Familien']);
    await p.click('comm.request.remind');
    expect(p.text('comm.request.done')).toEqual(['Erinnerte Familien: 4.']);
    await p.click('comm.request.change');
    await p.type('comm.request.day', '15.01.2027');
    now = { ...out, version: 2n, answerUntil: day(15) };
    await p.click('comm.request.change.save');
    expect(p.sent('ChangeListRequest')).toMatchObject([
      { announcementId: 'a', version: 1n, answerUntil: day(15), hintDays: 3 },
    ]);
    expect(p.text('comm.request.until')).toEqual(['15.01.2027']);
    await p.click('comm.request.withdraw');
    now = none;
    await p.click('comm.request.withdraw.yes');
    expect(p.sent('CancelAnnouncement')).toMatchObject([{ announcementId: 'a', version: 2n }]);
    expect(p.every('comm.request.reach')).toHaveLength(1);
  });

  it('changes and takes back the request she looked at, not one that somebody changed while she typed', async () => {
    let now: object = out;
    const p = await card(() => now, { ChangeListRequest: refuse(GrpcStatus.ABORTED, 'stale') });
    const moved = async (version: bigint) => {
      now = { ...out, version, answerUntil: day(20) };
      p.events.next({});
      await p.settle();
      expect(p.text('comm.request.until')).toEqual(['20.01.2027']);
    };
    await p.click('comm.request.change');
    await p.type('comm.request.day', '15.01.2027');
    await moved(2n);
    await p.click('comm.request.change.save');
    expect(p.sent('ChangeListRequest')).toMatchObject([{ version: 1n }]);
    // Now she reads that somebody was there, with what holds, and says it again.
    expect(p.text('comm.request.problem')[0]).toContain('Schau sie nochmals an');
    await p.click('comm.request.change.save');
    expect(p.sent('ChangeListRequest').at(-1)).toMatchObject({ version: 2n, answerUntil: day(15) });
    TestBed.resetTestingModule();
    now = out;
    const q = await card(() => now);
    await q.click('comm.request.withdraw');
    now = { ...out, version: 3n };
    q.events.next({});
    await q.settle();
    await q.click('comm.request.withdraw.yes');
    expect(q.sent('CancelAnnouncement')).toMatchObject([{ version: 1n }]);
  });

  it('offers nothing to whoever may not, and says why it was refused', async () => {
    const other = await card(() => ({ ...none, maySend: false }), {}, '');
    expect(other.every('comm.request')).toHaveLength(0);
    TestBed.resetTestingModule();
    const foreign = await card(() => ({ ...none, foreign: true }));
    expect(foreign.every('comm.request.foreign')).toHaveLength(1);
    expect(foreign.every('comm.request.send')).toHaveLength(0);
    TestBed.resetTestingModule();
    const over = await card(() => ({ ...out, over: true }), {
      ChangeListRequest: refuse(GrpcStatus.ABORTED, 'stale'),
    });
    expect(over.every('comm.request.over')).toHaveLength(1);
    expect(over.every('comm.request.remind')).toHaveLength(0);
    await over.click('comm.request.change');
    await over.click('comm.request.change.save');
    expect(over.text('comm.request.problem')[0]).toContain('Jemand hat die Anfrage inzwischen geändert');
    TestBed.resetTestingModule();
    const gone = await card(() => none, { GetListRequest: refuse(GrpcStatus.UNAVAILABLE, 'offline') }, '');
    expect(gone.every('comm.request')).toHaveLength(0);
  });
});

describe('Deine Antworten', () => {
  const NUMBER = ChildFieldKind.CHILD_FIELD_KIND_NUMBER;
  const YES = ChildFieldKind.CHILD_FIELD_KIND_YES_NO;
  const written = (text: string) => ({ value: { $case: 'text' as const, text } });
  const asked = (persons: string, more: object = {}) =>
    GetListQuestionsResponse.fromPartial({
      mayAnswer: true,
      questions: [
        {
          fieldId: 'n',
          unitId: 'home',
          name: 'Anzahl Personen',
          kind: NUMBER,
          answered: !!persons,
          value: persons ? written(persons) : undefined,
        },
        { fieldId: 'y', unitId: 'leo', childName: 'Leo', name: 'Theater', kind: YES },
      ],
      ...more,
    });

  it('keeps what she types while the other parent answers, and sends only what is new', async () => {
    let now = asked('2');
    const p = await render(
      ListQuestionsCard,
      { announcementId: 'a' },
      { GetListQuestions: () => now },
      'comm.questions',
    );
    expect(p.every('comm.question')).toHaveLength(2);
    await p.click('form.edit.yes');
    now = asked('5');
    p.events.next({});
    await p.settle();
    expect((p.every('form.edit.number')[0] as HTMLInputElement).value).toBe('5');
    expect(p.every('form.edit.yes')[0]!.getAttribute('aria-pressed')).toBe('true');
    await p.click('comm.questions.send');
    expect(p.sent('AnswerListQuestions')).toMatchObject([
      { announcementId: 'a', answers: [{ fieldId: 'y', unitId: 'leo', value: { value: { yesNo: true } } }] },
    ]);
    expect(p.every('comm.questions.saved')).toHaveLength(1);
  });

  it('says of an answer that does not open that it stays, and offers no other', async () => {
    const data = asked('2');
    data.questions[0] = { ...data.questions[0]!, value: undefined, unreadable: true };
    const p = await render(
      ListQuestionsCard,
      { announcementId: 'a' },
      { GetListQuestions: () => data },
      'comm.questions',
    );
    expect(p.text('comm.question.unreadable')[0]).toContain('lässt sich im Moment nicht öffnen');
    expect(p.every('form.edit.number')).toHaveLength(0);
    await p.click('comm.questions.send');
    expect(p.sent('AnswerListQuestions')).toMatchObject([{ answers: [{ fieldId: 'y' }] }]);
  });

  it('says that the last day is over, also when it passes while she types', async () => {
    let now = asked('2');
    const p = await render(
      ListQuestionsCard,
      { announcementId: 'a' },
      { GetListQuestions: () => now, AnswerListQuestions: refuse(GrpcStatus.FAILED_PRECONDITION, 'late') },
      'comm.questions',
    );
    now = asked('2', { over: true, mayAnswer: false });
    await p.click('comm.questions.send');
    const over = 'Die Frist ist abgelaufen. Bitte melden Sie sich bei der Schule.';
    expect(p.text('comm.questions.over')).toEqual([over]);
    expect(p.every('comm.questions.problem')).toHaveLength(1);
    expect(p.every('comm.questions.send')).toHaveLength(0);
    expect((p.every('form.edit.number')[0] as HTMLInputElement).readOnly).toBe(true);
  });
});
