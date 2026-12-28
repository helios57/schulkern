import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { provideNgGoRpc } from 'nggorpc';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { Epoch } from '../../../../gen/schulkern/epochs/v1/catalog';
import { GetEnrolmentOverviewResponse } from '../../../../gen/schulkern/epochs/v1/enrolments';
import { FeedbackRoute } from '../../../core/feedback/feedback-route';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';
import { ModulesApi } from '../teacher/modules.api';
import { EnrolmentsApi } from './enrolments.api';
import { EnrolmentsPage } from './enrolments.page';

describe('the enrolments page (slice 2D.12)', () => {
  async function render(role: Role, readOnly: boolean) {
    const answer = GetEnrolmentOverviewResponse.fromPartial({
      epoch: Epoch.fromPartial({ id: 'e2', number: 2 }),
      studentCount: 20,
      readOnly,
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideNgGoRpc(),
        SessionStore,
        ModulesApi,
        { provide: EnrolmentsApi, useValue: { overview: () => Promise.resolve(answer) } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    TestBed.inject(SessionStore).me.set({
      userId: '0198',
      firstName: 'Petra',
      lastName: 'Lang',
      email: 'petra@example.ch',
      roles: [role],
      features: ['epochs'],
      today: { year: 2027, month: 1, day: 11 },
      appearance: undefined,
      locale: 'de-CH',
      env: 'development',
      build: 'dev',
      appearanceVersion: 0n,
      device: '',
      gradeLabels: [],
      yearReports: false,
      weekPlans: false,
      chores: false,
      studyTimeName: '',
      roleNames: [],
    });
    const fixture = TestBed.createComponent(EnrolmentsPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    return (id: string) => el.querySelector(`[data-e2e="${id}"]`);
  }

  it('shows the overview of a reader without any action, with the read-only line', async () => {
    const at = await render(Role.ROLE_TEACHER, true);
    expect(at('enrolments.tiles')).not.toBeNull();
    expect(at('enrolments.remind')).toBeNull();
    expect(at('enrolments.readonly')).not.toBeNull();
  });

  it('keeps the reminder off for the school admin as well while the server says read only', async () => {
    const at = await render(Role.ROLE_SCHOOL_ADMIN, true);
    expect(at('enrolments.remind')).toBeNull();
  });

  it('offers the reminder to the school admin', async () => {
    const at = await render(Role.ROLE_SCHOOL_ADMIN, false);
    expect(at('enrolments.remind')).not.toBeNull();
    expect(at('enrolments.readonly')).toBeNull();
  });
  it('names no feedback route when the answer arrives after the page is gone', async () => {
    let answer!: (r: GetEnrolmentOverviewResponse) => void;
    const late = new Promise<GetEnrolmentOverviewResponse>((resolve) => (answer = resolve));
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideNgGoRpc(),
        SessionStore,
        ModulesApi,
        { provide: EnrolmentsApi, useValue: { overview: () => late } },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(EnrolmentsPage);
    fixture.destroy();
    answer(GetEnrolmentOverviewResponse.fromPartial({ epoch: Epoch.fromPartial({ id: 'e2', number: 2 }) }));
    await late;
    await Promise.resolve();
    expect(TestBed.inject(FeedbackRoute).current()).toBeNull();
  });
});
