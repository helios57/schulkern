import { Role } from '../../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../../../core/rpc/session.store';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { of } from 'rxjs';
import { GetWeekGridResponse, Plan } from '../../../../gen/schulkern/epochs/v1/plans';
import { GetSelfModuleResponse, SelfModuleState } from '../../../../gen/schulkern/epochs/v1/self_modules';
import { PlanApi } from './plan.api';
import { SelfModuleApi } from './self-module.api';
import { SelfModulePage } from './self-module.page';
import { TimeLogCard } from './time-log';

// The revision of a self module (UJ-15.S23): the form opens once it holds the proposal, so nothing typed is replaced.

const asked = GetSelfModuleResponse.fromPartial({
  canAct: true,
  coachName: 'Lukas Meier',
  selfModule: {
    id: 's',
    studentId: 'nora',
    state: SelfModuleState.SELF_MODULE_STATE_REVISION_REQUESTED,
    fields: { title: 'Podcast', goals: 'Ein Interview', workloadTenths: 20 },
  },
});

describe('SelfModulePage', () => {
  it('opens the form of a revision only when the week grid and the plan are there too', async () => {
    let grid!: (g: GetWeekGridResponse) => void;
    const changes = signal(0);
    const plan = {
      changes,
      child: signal(''),
      behalf: signal(''),
      children: signal([]),
      ensureChildren: () => Promise.resolve(),
      grid: () => new Promise<GetWeekGridResponse>((resolve) => (grid = resolve)),
      plan: () => Promise.resolve({ coachName: 'Lukas Meier', plan: Plan.fromPartial({}) }),
    };
    const params = convertToParamMap({ id: 's' });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: PlanApi, useValue: plan },
        { provide: SessionStore, useValue: { view: () => Role.ROLE_STUDENT_OS, features: () => [] } },
        { provide: SelfModuleApi, useValue: { changes, get: () => Promise.resolve(asked) } },
        {
          provide: ActivatedRoute,
          useValue: { snapshot: { paramMap: params, queryParamMap: convertToParamMap({}) }, paramMap: of(params) },
        },
      ],
    });
    TestBed.overrideComponent(SelfModulePage, { remove: { imports: [TimeLogCard] } });
    const fixture = TestBed.createComponent(SelfModulePage);
    const host = fixture.nativeElement as HTMLElement;
    const settle = async () => {
      fixture.detectChanges();
      for (let tick = 0; tick < 8; tick++) await Promise.resolve();
      await fixture.whenStable();
      fixture.detectChanges();
    };
    const title = () => host.querySelector<HTMLInputElement>('[data-e2e="self.field.title"]');
    await settle();
    expect(host.querySelector('[data-e2e="self.banner.revision"]')).not.toBeNull();
    expect(title()).toBeNull();

    grid(GetWeekGridResponse.fromPartial({ epoch: { id: 'e', number: 2 } }));
    await settle();
    expect(title()!.value).toBe('Podcast');
    // A live reload keeps what is typed.
    title()!.value = 'Podcast über den Wald';
    title()!.dispatchEvent(new Event('input'));
    changes.update((n) => n + 1);
    await settle();
    grid(GetWeekGridResponse.fromPartial({ epoch: { id: 'e', number: 2 } }));
    await settle();
    expect(title()!.value).toBe('Podcast über den Wald');
  });
});
