import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import {
  ListScheduleRequestsResponse,
  ScheduleRequest,
  ScheduleRequestState as State,
  ScheduleRule,
} from '../../../gen/schulkern/schedules/v1/schedules';
import { I18n } from '../../core/i18n/i18n';
import { ScheduleDecisionPage } from './decision.page';
import { SchedulesApi } from './schedules.api';
import { schedulesDictionary } from './schedules.i18n';

// UJ-02.E38, E39: Karin Tobler has the requests open while another school admin, Andrea Brunner, decides one of them.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const LOW = { rule: ScheduleRule.SCHEDULE_RULE_BELOW_MINIMUM, halfDays: 4, minimum: 5 };

function request(name: string, low = false, version = 1n, inPast = false): ScheduleRequest {
  return ScheduleRequest.fromPartial({
    id: name,
    studentId: name,
    studentName: `${name} Keller`,
    studentFirstName: name,
    state: State.SCHEDULE_REQUEST_STATE_SUBMITTED,
    before: '1111001010',
    after: low ? '1111000000' : '1111101010',
    effectiveFrom: day(2026, 10, 19),
    reason: 'Ich arbeite neu am Freitag.',
    requestedByName: 'Mirjam Keller',
    preview: {
      before: '1111001010',
      after: low ? '1111000000' : '1111101010',
      scheduleVersion: version,
      inPast,
      warnings: low ? [LOW] : [],
    },
  });
}

const by = (r: ScheduleRequest, state: State, name = 'Andrea Brunner'): ScheduleRequest =>
  ScheduleRequest.fromPartial({
    ...r,
    preview: undefined,
    state,
    decidedByName: name,
    decidedAt: new Date('2026-10-05T12:05:00Z'),
  });

describe('the decision page with two school admins', () => {
  async function render(open: ScheduleRequest[]) {
    const lists = { open, decided: [] as ScheduleRequest[] };
    const changes = signal(0);
    const sent: string[] = [];
    const outcome: { error?: unknown; gate?: Promise<void>; read?: Promise<void> } = {};
    const store = async (what: string) => {
      await outcome.gate;
      if (outcome.error) throw outcome.error as Error;
      sent.push(what);
      return undefined;
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        {
          provide: SchedulesApi,
          useValue: {
            changes,
            requests: async () => {
              const answer = ListScheduleRequestsResponse.fromPartial(lists);
              await outcome.read;
              return answer;
            },
            approve: (_key: string, id: string, _version: bigint, reason: string) => store(`approve ${id}: ${reason}`),
            reject: (_key: string, id: string, reason: string) => store(`reject ${id}: ${reason}`),
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('schedules', schedulesDictionary);
    const fixture = TestBed.createComponent(ScheduleDecisionPage);
    const settle = async () => {
      for (let round = 0; round < 4; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        // The page loads and decides through promises: let them run, and draw after each round.
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
    return {
      text: (id: string) => at(id)?.textContent?.trim(),
      field: (id: string) => (at(id) as HTMLInputElement | null)?.value,
      click: async (id: string) => {
        at(id)!.click();
        await settle();
      },
      pick: async (name: string) => {
        [...el.querySelectorAll<HTMLElement>('[data-e2e="decide.row"]')]
          .find((r) => r.textContent!.includes(name))!
          .click();
        await settle();
      },
      type: async (id: string, text: string) => {
        const input = at(id) as HTMLInputElement;
        input.value = text;
        input.dispatchEvent(new Event('input'));
        await settle();
      },
      /** The other admin's decision reaches the page. */
      other: async (left: ScheduleRequest[], decided: ScheduleRequest[]) => {
        lists.open = left;
        lists.decided = decided;
        changes.update((n) => n + 1);
        await settle();
      },
      lists,
      sent,
      outcome,
      split: () => at('decide.detail')!.parentElement!.classList.contains('sk-split'),
      disabled: (id: string) => (at(id) as HTMLButtonElement).disabled,
      settle,
    };
  }

  it('keeps a request somebody else rejected on the page, without its form, and never sends its reason for the next child', async () => {
    const [leo, mael] = [request('Leo'), request('Mael')];
    const page = await render([leo, mael]);
    await page.click('decide.reject');
    await page.type('decide.reject.reason', 'Leo braucht den Freitag für die Therapie.');
    await page.other([mael], [by(leo, State.SCHEDULE_REQUEST_STATE_REJECTED)]);

    expect(page.text('decide.name')).toBe('Leo Keller');
    expect(page.text('decide.settled')).toBe(
      'Andrea Brunner hat das Gesuch für Leo Keller um 14:05 abgelehnt. Es ist nichts mehr zu entscheiden.',
    );
    for (const id of ['decide.reject.reason', 'decide.reject.send', 'decide.reject', 'decide.approve'])
      expect(page.text(id), id).toBeUndefined();

    await page.pick('Mael');
    expect(page.text('decide.settled')).toBeUndefined();
    expect(page.text('decide.reject.reason')).toBeUndefined();
    await page.click('decide.reject');
    expect(page.field('decide.reject.reason')).toBe('');
    await page.click('decide.reject.send');
    expect(page.text('decide.reject.missing')).toBe('Bitte einen Grund angeben.');
    expect(page.sent).toEqual([]);
    await page.type('decide.reject.reason', 'Der Freitag ist voll.');
    await page.click('decide.reject.send');
    expect(page.sent).toEqual(['reject Mael: Der Freitag ist voll.']);
  });

  it('does the same with the reason of an exception', async () => {
    const [leo, mael] = [request('Leo', true), request('Mael', true)];
    const page = await render([leo, mael]);
    await page.type('decide.override', 'reduziertes Pensum bis Ostern');
    await page.other([mael], [by(leo, State.SCHEDULE_REQUEST_STATE_APPROVED)]);
    expect(page.text('decide.settled')).toContain('Andrea Brunner hat das Gesuch für Leo Keller um 14:05 bewilligt.');
    expect(page.text('decide.override')).toBeUndefined();
    await page.pick('Mael');
    expect(page.field('decide.override')).toBe('');
    await page.click('decide.approve');
    expect(page.text('decide.override.missing')).toContain('Bitte eine Begründung angeben.');
    expect(page.sent).toEqual([]);
  });

  it('keeps what is typed while another request is decided', async () => {
    const [leo, mael] = [request('Leo', true), request('Mael')];
    const page = await render([leo, mael]);
    await page.type('decide.override', 'bis Ostern');
    await page.other([leo], [by(mael, State.SCHEDULE_REQUEST_STATE_APPROVED)]);
    expect(page.field('decide.override')).toBe('bis Ostern');
    await page.click('decide.approve');
    expect(page.sent).toEqual(['approve Leo: bis Ostern']);
  });

  it('says that the own decision was not stored when somebody else was faster', async () => {
    const leo = request('Leo');
    const page = await render([leo, request('Mael')]);
    page.outcome.error = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'decided');
    page.lists.open = [request('Mael')];
    page.lists.decided = [by(leo, State.SCHEDULE_REQUEST_STATE_REJECTED)];
    await page.click('decide.approve');
    expect(page.text('decide.name')).toBe('Leo Keller');
    expect(page.text('decide.settled')).toContain(
      'Andrea Brunner hat das Gesuch für Leo Keller um 14:05 abgelehnt. Es ist nichts mehr zu entscheiden. Dein Entscheid wurde nicht gespeichert.',
    );
    expect(page.text('decide.sendFailed')).toBeUndefined();
  });

  it('says that an approval after the first day changes weeks that have passed, also on a page left open over midnight', async () => {
    const page = await render([request('Leo')]);
    expect(page.text('decide.past')).toBeUndefined();
    // Nothing happens at the school overnight; she comes back to the open page.
    page.lists.open = [request('Leo', false, 1n, true)];
    document.dispatchEvent(new Event('visibilitychange'));
    await page.settle();
    expect(page.text('decide.past')).toBe(
      'Der 19.10.2026 ist vorbei. Eine Bewilligung ändert auch die Wochen, die seither vergangen sind.',
    );
    expect(page.text('decide.approve')).toBe('Bewilligen');
  });

  it('opens no other request while a decision is on its way', async () => {
    const [leo, mael] = [request('Leo'), request('Mael')];
    const page = await render([leo, mael]);
    let answer = () => {};
    page.outcome.gate = new Promise((done) => (answer = done));
    await page.click('decide.approve');
    expect(page.disabled('decide.row')).toBe(true);
    await page.pick('Mael');
    expect(page.text('decide.name')).toBe('Leo Keller');
    page.lists.open = [mael];
    page.lists.decided = [by(leo, State.SCHEDULE_REQUEST_STATE_APPROVED, 'Karin Tobler')];
    answer();
    await page.settle();
    expect(page.text('decide.done')).toContain('Bewilligt. Der neue Stundenplan von Leo');
    expect(page.text('decide.name')).toBe('Mael Keller');
    expect(page.disabled('decide.row')).toBe(false);
  });

  it('says that the decision was not stored also when a later load brings the changed timetable', async () => {
    const page = await render([request('Leo')]);
    page.outcome.error = new GrpcError(GrpcStatus.ABORTED, 'schedule_changed');
    // The load after the refusal is slow, and the live event starts another one before it is there.
    let arrive = () => {};
    page.outcome.read = new Promise((done) => (arrive = done));
    await page.click('decide.approve');
    page.outcome.read = undefined;
    await page.other([request('Leo', false, 2n)], []);
    arrive();
    await page.settle();
    expect(page.text('decide.stale')).toBe(
      'Die Halbtage von Leo haben sich inzwischen geändert. Dein Entscheid wurde nicht gespeichert. Die Vorschau ist neu berechnet: bitte prüfen und nochmals entscheiden.',
    );
    expect(page.text('decide.sendFailed')).toBeUndefined();
  });

  it('uses the whole width when no open request is left beside the decided one', async () => {
    const leo = request('Leo');
    const page = await render([leo]);
    expect(page.split()).toBe(true);
    await page.other([], [by(leo, State.SCHEDULE_REQUEST_STATE_APPROVED)]);
    expect(page.text('decide.settled')).toContain('Andrea Brunner');
    expect(page.split()).toBe(false);
  });

  it('has nothing to approve when only the midday was asked for and the school has none any more (UJ-03.E86)', async () => {
    const week = { before: '1111001010', after: '1111001010', beforeMiddays: '00000', afterMiddays: '10000' };
    const r = request('Leo');
    const only = ScheduleRequest.fromPartial({ ...r, ...week, preview: { ...r.preview, ...week } });
    const page = await render([only]);
    expect(page.text('decide.change')).toContain('Die Schule hat keine Mittagszeit mehr.');
    expect(page.text('decide.noMidday')).toContain('Mirjam Keller zieht es zurück');
    expect(page.text('decide.approve')).toBeUndefined();
    expect(page.text('decide.reject')).toBe('Ablehnen');
  });

  it('approves a half-day and a midday of which only the hidden midday is left, in a school without one', async () => {
    const r = request('Leo');
    const mixed = ScheduleRequest.fromPartial({
      ...r,
      beforeMiddays: '00000',
      afterMiddays: '10000',
      preview: { ...r.preview, before: r.after, after: r.after, beforeMiddays: '00000', afterMiddays: '10000' },
    });
    const page = await render([mixed]);
    expect(page.text('decide.change')).toBe('7 → 7 Halbtage · keine Änderung');
    expect(page.text('decide.noMidday')).toBeUndefined();
    await page.click('decide.approve');
    expect(page.sent).toEqual(['approve Leo: ']);
  });

  it('names the first week that changes, and its day', async () => {
    const r = request('Leo');
    const later = ScheduleRequest.fromPartial({
      ...r,
      preview: { ...r.preview, changesFrom: day(2026, 11, 2) },
    });
    const page = await render([later]);
    expect(page.text('decide.change')).toBe('6 → 7 Halbtage · dazu: Fr Vormittag, erst ab 02.11.2026');
    await page.click('decide.approve');
    expect(page.text('decide.done')).toContain('gilt ab 02.11.2026, der bisherige endet am 01.11.2026');
  });
});
