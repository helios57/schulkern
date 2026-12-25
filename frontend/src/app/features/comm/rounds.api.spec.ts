import { describe, expect, it, vi } from 'vitest';
import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject } from 'rxjs';
import { ConferenceStatus, ConferenceView } from '../../../gen/schulkern/comm/v1/conference_rounds';
import { RoundsApi } from './rounds.api';

const view = (levelId: string): ConferenceView => ({
  roundId: '',
  levelId,
  siteId: '',
  userId: '',
  status: ConferenceStatus.CONFERENCE_STATUS_UNSPECIFIED,
  byPerson: false,
});

describe('RoundsApi', () => {
  it('keeps the last of several quick choices, one call after the other (UJ-04.S94)', async () => {
    const sent: { level: string; answer: Subject<object> }[] = [];
    const request = (_service: unknown, _method: unknown, r: { choice: ConferenceView }) => {
      const answer = new Subject<object>();
      sent.push({ level: r.choice.levelId, answer });
      return answer;
    };
    TestBed.configureTestingModule({
      providers: [RoundsApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    const api = TestBed.inject(RoundsApi);
    const done = api.keep(view('a'));
    void api.keep(view('b'));
    void api.keep(view('c'));
    expect(sent.map((s) => s.level)).toEqual(['a']);
    // The first one fails; the choice that waits is sent all the same.
    sent[0]!.answer.error(new Error('no network'));
    await vi.waitFor(() => expect(sent.map((s) => s.level)).toEqual(['a', 'c']));
    sent[1]!.answer.next({});
    await done;
  });
});
