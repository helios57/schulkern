import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { Subject, of } from 'rxjs';
import { EventStream } from '../../../core/rpc/events';
import { PlanApi } from './plan.api';

/** An event stream of which the test sends the events by type. */
class FakeEvents {
  private readonly subjects = new Map<string, Subject<unknown>>();
  readonly snapshots = new Subject<void>();
  of(type: string): Subject<unknown> {
    if (!this.subjects.has(type)) this.subjects.set(type, new Subject());
    return this.subjects.get(type)!;
  }
  send(type: string): void {
    this.of(type).next({ type });
  }
}

describe('PlanApi (slice 2D.21)', () => {
  it('loads the planner and the search list again when the date of the year planning changes', () => {
    const events = new FakeEvents();
    TestBed.configureTestingModule({
      providers: [
        PlanApi,
        { provide: EventStream, useValue: events },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({}) } },
      ],
    });
    const api = TestBed.inject(PlanApi);
    const before = api.changes();
    events.send('schulkern.epochs.v1.YearPlanningChanged');
    expect(api.changes()).toBe(before + 1);
    events.send('schulkern.epochs.v1.SomethingElse');
    expect(api.changes()).toBe(before + 1);
  });

  it('reads the children again when they changed, and when the stream asks for a reload', async () => {
    const events = new FakeEvents();
    let coach = 'Lukas Meier';
    const request = () => of({ children: [{ studentId: 'nora', coachName: coach }] });
    TestBed.configureTestingModule({
      providers: [
        PlanApi,
        { provide: EventStream, useValue: events },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
      ],
    });
    const api = TestBed.inject(PlanApi);
    await api.ensureChildren();
    const next = async (name: string, tell: () => void) => {
      const before = api.changes();
      coach = name;
      tell();
      await vi.waitFor(() => expect(api.changes()).toBe(before + 1));
      expect(api.children()[0]!.coachName).toBe(name);
    };
    await next('Petra Lang', () => events.send('schulkern.core.v1.ChildrenChanged'));
    await next('Simon Hunziker', () => events.snapshots.next());
  });

  it('undoes a replacement in one call that names what was chosen instead', async () => {
    const sent: unknown[] = [];
    const request = (_service: unknown, _method: unknown, message: object) => {
      sent.push({ ...message, idempotencyKey: '' });
      return of({ plan: undefined, modules: [] });
    };
    TestBed.configureTestingModule({
      providers: [PlanApi, { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } }],
    });
    await TestBed.inject(PlanApi).undo({ student: 's', removal: 'r', titles: ['Töpfern'], took: 'e' });
    expect(sent).toEqual([{ idempotencyKey: '', studentId: 's', removalId: 'r', insteadEnrolmentId: 'e' }]);
  });
});
