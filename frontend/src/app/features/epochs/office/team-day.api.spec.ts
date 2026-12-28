import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, of, throwError } from 'rxjs';
import { TeamDayApi } from './team-day.api';

// UJ-17.S248: a second click after a lost answer enters the meeting once.
describe('TeamDayApi', () => {
  it('sends the same meeting again under the same key until an answer came', async () => {
    const keys: string[] = [];
    let lost = true;
    const request = (_s: unknown, _m: unknown, r: { idempotencyKey: string }): Observable<unknown> => {
      keys.push(r.idempotencyKey);
      return lost ? throwError(() => new Error('lost')) : of({ warnings: [] });
    };
    TestBed.configureTestingModule({
      providers: [TeamDayApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    const api = TestBed.inject(TeamDayApi);
    const meeting = {
      meetingId: '',
      expectedVersion: 0n,
      date: undefined,
      startsAt: '16:00',
      endsAt: '',
      title: 'Besprechung',
      userIds: ['a'],
      anyway: false,
    };
    await expect(api.meeting(meeting)).rejects.toThrow('lost');
    lost = false;
    await api.meeting({ ...meeting });
    await api.meeting({ ...meeting });
    expect([keys[0] === keys[1], keys[1] === keys[2]]).toEqual([true, false]);
  });
});
