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
import { SessionStore } from '../../core/rpc/session.store';
import { ScheduleDecisionPage } from './decision.page';
import { SchedulesApi } from './schedules.api';
import { schedulesDictionary } from './schedules.i18n';

// UJ-02.E38, E39: Karin Tobler has the requests open while another school admin, Andrea Brunner, decides one of them.

const day = (year: number, month: number, d: number) => ({ year, month, day: d });
const LOW = { rule: ScheduleRule.SCHEDULE_RULE_BELOW_MINIMUM, halfDays: 4, minimum: 5 };

function request(name: string, low = false): ScheduleRequest {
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
      scheduleVersion: 1n,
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
    const outcome: { error?: unknown } = {};
    const store = (what: string) => {
      if (outcome.error) return Promise.reject(outcome.error as Error);
      sent.push(what);
      return Promise.resolve(undefined);
    };
    const me = signal({ today: day(2026, 10, 5) });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SessionStore, useValue: { me } },
        {
          provide: SchedulesApi,
          useValue: {
            changes,
            requests: () => Promise.resolve(ListScheduleRequestsResponse.fromPartial(lists)),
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
      me,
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

  it('says that an approval after the first day changes weeks that have passed', async () => {
    const page = await render([request('Leo')]);
    expect(page.text('decide.past')).toBeUndefined();
    page.me.set({ today: day(2026, 10, 19) });
    await page.settle();
    expect(page.text('decide.past'), 'on the first day nothing has passed').toBeUndefined();
    page.me.set({ today: day(2026, 10, 20) });
    await page.settle();
    expect(page.text('decide.past')).toBe(
      'Der 19.10.2026 ist vorbei. Eine Bewilligung ändert auch die Wochen, die seither vergangen sind.',
    );
    expect(page.text('decide.approve')).toBe('Bewilligen');
  });
});
