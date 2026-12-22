import { signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject } from 'rxjs';
import { Absence, Recipient, RecipientKind } from '../../../gen/schulkern/comm/v1/messages';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { AwayCard } from './away-card';
import { commDictionary } from './comm.i18n';
import { arrivalNote } from './message-labels';
import { MessagesApi } from './messages.api';

// The card *Abwesenheit* (slice 8A.4) around a transport the test answers: typed text and refusals, which the journey does not reach.

interface Call {
  method: string;
  request: Record<string, unknown>;
  answer: Subject<unknown>;
}

const el = (f: ComponentFixture<unknown>, e2e: string) =>
  (f.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${e2e}"]`);
const box = (f: ComponentFixture<unknown>, e2e: string) => el(f, e2e) as HTMLInputElement;

async function settle(f: ComponentFixture<unknown>): Promise<void> {
  for (let round = 0; round < 4; round++) {
    f.detectChanges();
    await f.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
}

describe('the absence of a teacher', () => {
  let calls: Call[];
  let f: ComponentFixture<AwayCard>;
  const last = (method: string) => calls.filter((c) => c.method === method).at(-1)!;
  const reply = (c: Call, value: unknown) => {
    c.answer.next(value);
    c.answer.complete();
  };
  const type = async (e2e: string, text: string) => {
    box(f, e2e).value = text;
    box(f, e2e).dispatchEvent(new Event(e2e.endsWith('delegate') ? 'change' : 'input'));
    await settle(f);
  };
  const click = async (e2e: string) => {
    el(f, e2e)!.click();
    await settle(f);
  };
  /** Where the keyboard is. */
  const focused = () => (document.activeElement as HTMLElement | null)?.dataset['e2e'];
  const teachers = [
    { id: 'r', name: 'Ruth Ammann' },
    { id: 'p', name: 'Petra Lang' },
  ];
  const none = { absences: [], teachers, schoolReply: 'Bis {Datum} weg. {Vertretung} liest.' };
  const day = (d: number) => ({ year: 2026, month: 11, day: d });
  const absence = Absence.fromPartial({
    id: 'a',
    version: 4n,
    firstDay: day(9),
    lastDay: day(12),
    delegateId: 'r',
    delegateName: 'Ruth Ammann',
  });

  beforeEach(async () => {
    calls = [];
    const transport = {
      request: (_: unknown, m: { name: string }, request: Record<string, unknown>) => {
        const answer = new Subject<unknown>();
        calls.push({ method: m.name, request, answer });
        return answer;
      },
    };
    TestBed.configureTestingModule({
      providers: [
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: SessionStore, useValue: { view: signal(0), me: signal({ userId: 'u' }) } },
      ],
    });
    // The dictionary is there before the card asks for it, and the card has asked before the test goes on.
    await TestBed.inject(I18n).register('comm', commDictionary);
    f = TestBed.createComponent(AwayCard);
    await TestBed.inject(I18n).register('comm', commDictionary);
    await settle(f);
    reply(last('GetOutOfOffice'), none);
    await settle(f);
  });

  it('shows her words as a family reads them, and keeps what she typed', async () => {
    await click('account.away.new');
    expect(focused()).toBe('account.away.first');
    expect(box(f, 'account.away.reply').value).toBe(none.schoolReply);
    await type('account.away.first', '9.11.2026');
    await type('account.away.last', '12.11.2026');
    await type('account.away.delegate', 'r');
    const preview = () => el(f, 'account.away.preview')!.textContent;
    expect(preview()).toBe('Bis 12.11.2026 weg. Ruth Ammann liest.');
    // Another change reads the card again: the form stands as she typed it.
    f.debugElement.injector.get(MessagesApi).reload();
    await settle(f);
    reply(last('GetOutOfOffice'), { ...none, absences: [absence] });
    await settle(f);
    expect(box(f, 'account.away.first').value).toBe('9.11.2026');
    await click('account.away.save');
    expect(last('SetOutOfOffice').request).toMatchObject({
      absence: { id: '', version: 0n, firstDay: day(9), lastDay: day(12), delegateId: 'r', reply: '' },
      remove: false,
      anyway: false,
    });
    // Ruth is away on a day of these: a question, and nothing is saved until she says so.
    reply(last('SetOutOfOffice'), {
      outOfOffice: none,
      delegateAway: { ...absence, firstDay: day(10), lastDay: day(10) },
    });
    await settle(f);
    expect(el(f, 'account.away.question')!.textContent).toContain(
      'Ruth Ammann ist vom 10.11.2026 bis 10.11.2026 selbst abwesend.',
    );
    expect(box(f, 'account.away.last').value).toBe('12.11.2026');
    expect(focused()).toBe('account.away.anyway');
    await click('account.away.anyway');
    expect(last('SetOutOfOffice').request).toMatchObject({ anyway: true });
    const away = { ...absence, delegateAwayFrom: day(10), delegateAwayUntil: day(10) };
    reply(last('SetOutOfOffice'), {
      outOfOffice: { ...none, absences: [away, { ...absence, id: 'b', delegateGone: true }] },
    });
    await settle(f);
    expect(focused()).toBe('account.away.new');
    const all = [...(f.nativeElement as HTMLElement).querySelectorAll('[data-e2e="account.away.now"]')];
    expect(all.map((x) => x.querySelector('[data-e2e="account.away.warning"]')!.textContent)).toEqual([
      expect.stringContaining('selbst abwesend'),
      expect.stringContaining('kann nicht mehr einspringen'),
    ]);

    // An older tab: what she typed stays until she asks for the new state.
    await click('account.away.edit');
    await type('account.away.reply', ' Im Lager bis {Datum}. ');
    expect(preview()).toBe('Im Lager bis 12.11.2026.');
    await click('account.away.save');
    expect(last('SetOutOfOffice').request).toMatchObject({
      absence: { id: 'a', version: 4n, reply: 'Im Lager bis {Datum}.' },
    });
    last('SetOutOfOffice').answer.error(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    await settle(f);
    expect(el(f, 'account.away.error')!.textContent).toContain('Jemand anderes hat inzwischen gespeichert.');
    expect(box(f, 'account.away.reply').value).toBe(' Im Lager bis {Datum}. ');
    await click('account.away.reload');
    reply(last('GetOutOfOffice'), { ...none, absences: [{ ...absence, version: 5n, reply: 'Neu' }] });
    await settle(f);
    expect(box(f, 'account.away.reply').value).toBe('Neu');
    await click('account.away.cancel');
    expect(focused()).toBe('account.away.edit');
    await click('account.away.remove');
    expect(last('SetOutOfOffice').request).toMatchObject({ absence: { id: 'a', version: 5n }, remove: true });
    reply(last('SetOutOfOffice'), { outOfOffice: none });
    await settle(f);
    expect(focused()).toBe('account.away.new');
  });

  it('says at the field what is wrong', async () => {
    await click('account.away.new');
    const wrong = () => el(f, 'account.away')!.querySelector('.sk-error')?.textContent?.trim();
    await click('account.away.save');
    expect(wrong()).toContain('das nicht vorbei ist');
    await type('account.away.first', '09.11.2026');
    await click('account.away.save');
    expect(wrong()).toContain('ab dem ersten Tag');
    expect(focused()).toBe('account.away.last');
    await type('account.away.last', '12.11.2026');
    await click('account.away.save');
    expect(wrong()).toBe('Bitte wähle, wer dich vertritt.');
    expect(calls.filter((c) => c.method === 'SetOutOfOffice')).toHaveLength(0);
    await type('account.away.delegate', 'p');
    await click('account.away.save');
    last('SetOutOfOffice').answer.error(new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'overlap'));
    await settle(f);
    expect(wrong()).toContain('schon eine Abwesenheit');
    expect(el(f, 'account.away.error')).toBeNull();
  });

  it('tells a family who reads, and when', () => {
    const i18n = TestBed.inject(I18n);
    const today = { year: 2026, month: 11, day: 10 };
    const to = Recipient.fromPartial({ kind: RecipientKind.RECIPIENT_KIND_TEACHER, name: 'Lukas Meier' });
    expect(arrivalNote(i18n, to, today)).toBe('');
    const away = { ...to, deputy: 'Ruth Ammann', awayUntil: day(12) };
    expect(arrivalNote(i18n, away, today)).toBe(
      'Lukas Meier ist bis 12.11.2026 abwesend. Ruth Ammann liest und antwortet.',
    );
    expect(arrivalNote(i18n, { ...away, quietUntil: new Date('2026-11-11T06:30:00Z') }, today)).toBe(
      'Lukas Meier ist bis 12.11.2026 abwesend. Ruth Ammann liest und antwortet. Ruth Ammann hat Ruhezeit und erhält die Nachricht morgen um 07:30.',
    );
    const waits = { ...to, waits: true, awayUntil: day(12), quietUntil: new Date('2026-11-13T06:30:00Z') };
    expect(arrivalNote(i18n, waits, today)).toBe(
      'Lukas Meier ist bis 12.11.2026 abwesend und erhält die Nachricht am Freitag, 13.11.2026, um 07:30.',
    );
    // His stand-in is away for a day: she gets it, not he.
    expect(
      arrivalNote(i18n, { ...waits, deputy: 'Ruth Ammann', quietUntil: new Date('2026-11-11T06:30:00Z') }, today),
    ).toBe('Lukas Meier ist bis 12.11.2026 abwesend. Ruth Ammann vertritt und erhält die Nachricht morgen um 07:30.');
  });
});
