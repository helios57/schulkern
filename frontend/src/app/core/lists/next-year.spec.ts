import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { NextCoach } from './next-year';

// REQ-CUST-ACAD-082; UJ-07.S23.
describe('another coach in the year in preparation', () => {
  it('keeps what else stands by hand and leaves a change of the current year open, also on the way back', async () => {
    const sent: unknown[] = [];
    const request = (_: unknown, method: { name: string }, body: { students?: unknown[] }) => {
      if (method.name === 'ListYearStudents')
        return of({
          students: [{ studentId: 'c', version: 4n, changed: true, choice: { classId: 'k', coachUserId: 'a' } }],
        });
      sent.push(...body.students!);
      return of({ versions: [{ studentId: 'c', version: 5n }] });
    };
    TestBed.configureTestingModule({
      providers: [NextCoach, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    const next = TestBed.inject(NextCoach);
    const back = await next.set('y', 'c', 'b');
    await next.save('y', back);
    expect(sent).toEqual([
      { studentId: 'c', version: 4n, choice: { classId: 'k', coachUserId: 'b' }, keepsOpen: true },
      { studentId: 'c', version: 5n, choice: { classId: 'k', coachUserId: 'a' }, keepsOpen: true },
    ]);
  });
});
