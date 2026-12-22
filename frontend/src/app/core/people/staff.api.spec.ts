import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Observable, Subject, of } from 'rxjs';
import { StaffRecoveryState } from '../../../gen/schulkern/core/v1/staff';
import { StaffApi } from './staff.api';

const recovery = (id: string, state = StaffRecoveryState.STAFF_RECOVERY_STATE_OPEN) => ({ id, state });

/** What is under way for the staff member on the page (UJ-11.S3): never somebody else's, never an older answer. */
describe('StaffApi', () => {
  function api(answers: (() => Observable<unknown>)[]): { api: StaffApi; sent: Record<string, unknown>[] } {
    const sent: Record<string, unknown>[] = [];
    const transport = {
      request: (_service: unknown, _method: unknown, request: Record<string, unknown>) => {
        sent.push(request);
        return answers.shift()!();
      },
    };
    TestBed.configureTestingModule({
      providers: [StaffApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } }],
    });
    return { api: TestBed.inject(StaffApi), sent };
  }

  it('shows the open recovery and closes the form once it is opened', async () => {
    const { api: staff, sent } = api([() => of({}), () => of({ recovery: recovery('r1') })]);
    await staff.load('lukas');
    expect(staff.recovery()).toBeNull();
    expect(staff.recoveryOpen()).toBe(false);
    staff.form.set('recovery');
    await staff.openRecovery('lukas', true, 'Telefon verloren');
    expect(sent[1]).toMatchObject({ userId: 'lukas', checkedInPerson: true, reason: 'Telefon verloren' });
    expect(staff.recoveryOpen()).toBe(true);
    expect(staff.form()).toBeNull();
  });

  it('drops the answer about the person shown before, and keeps the form of the same person', async () => {
    const first = new Subject<unknown>();
    const { api: staff } = api([() => first, () => of({}), () => of({})]);
    const lukas = staff.load('lukas');
    await staff.load('petra');
    first.next({ recovery: recovery('r1') });
    first.complete();
    await lukas;
    expect(staff.recovery()).toBeNull();
    staff.form.set('recovery');
    await staff.load('petra'); // a live event
    expect(staff.form()).toBe('recovery');
    staff.clear();
    expect(staff.form()).toBeNull();
  });
});
