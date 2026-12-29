import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { beforeEach, describe, expect, it } from 'vitest';
import { MyChild } from '../../../../gen/schulkern/core/v1/family';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { EpochState } from '../../../../gen/schulkern/epochs/v1/catalog';
import { PlanReader, WhoEnrols, asksWhom } from './who-enrols';

// REQ-CUST-ACAD-085 (UJ-02.S101, S103): who enrols, said to whoever only reads, and the way to the coach.
describe('who enrols', () => {
  let fixture: ComponentFixture<WhoEnrols>;
  let features = ['epochs', 'comm'];
  let view = Role.ROLE_GUARDIAN;
  const leo = MyChild.fromPartial({ studentId: 'leo', firstName: 'Leo' });

  beforeEach(() => {
    features = ['epochs', 'comm'];
    view = Role.ROLE_GUARDIAN;
    TestBed.configureTestingModule({
      imports: [WhoEnrols],
      providers: [
        provideRouter([]),
        {
          provide: I18n,
          useValue: { t: (k: string, p?: Record<string, string>) => `${k} ${p?.['name'] ?? ''}`.trim() },
        },
        { provide: SessionStore, useValue: { features: () => features, view: () => view } },
      ],
    });
  });

  const show = async (by: EnrolledBy, rest: { child?: MyChild; behalf?: string } = {}) => {
    fixture = TestBed.createComponent(WhoEnrols);
    fixture.componentRef.setInput('by', by);
    fixture.componentRef.setInput('coach', 'lukas');
    for (const [k, v] of Object.entries(rest)) fixture.componentRef.setInput(k, v);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    return [
      el.querySelector('[data-e2e="plan.readonly"]')!.textContent!.trim(),
      el.querySelector('[data-e2e="plan.message"]')?.getAttribute('href') ?? '',
    ];
  };

  it('names the child, the coach or the parents', async () => {
    const to = '/post/messages/new?student=leo&to=lukas';
    expect(await show(EnrolledBy.ENROLLED_BY_STUDENT, { child: leo })).toEqual(['plan.readonly.self Leo', to]);
    expect(await show(EnrolledBy.ENROLLED_BY_COACH, { child: leo })).toEqual(['plan.readonly.coach', to]);
    expect(await show(EnrolledBy.ENROLLED_BY_GUARDIAN)).toEqual([
      'plan.readonly.parents',
      '/post/messages/new?to=lukas',
    ]);
  });

  // UJ-02.E6: after the window the family asks the coach, or the office where she has none.
  it('says after the window whom to ask', async () => {
    const closed = async (coach: string) => {
      fixture = TestBed.createComponent(WhoEnrols);
      fixture.componentRef.setInput('closed', true);
      fixture.componentRef.setInput('coach', coach);
      fixture.componentRef.setInput('coachName', coach && 'Lukas Meier');
      fixture.componentRef.setInput('child', leo);
      await fixture.whenStable();
      const el = fixture.nativeElement as HTMLElement;
      return [
        el.querySelector('[data-e2e="plan.closed"]')!.textContent!.trim(),
        el.querySelector('[data-e2e="plan.message"]')?.getAttribute('href') ?? '',
      ];
    };
    expect(await closed('lukas')).toEqual(['plan.closed.coach', '/post/messages/new?student=leo&to=lukas']);
    expect(await closed('')).toEqual(['plan.closed.office', '']);
    // The secretary enrols nobody then either: she is not sent to herself.
    view = Role.ROLE_SECRETARY;
    expect((await closed(''))[0]).toBe('plan.closed.admin');
    expect((await closed('lukas'))[0]).toBe('plan.closed.staff');
  });

  // UJ-02.E6: after the window nobody of the family enrols, whoever did until then.
  it('sends the whole family to the coach after the window, and nobody who decides or reads only for information', () => {
    const family: PlanReader = { canAct: true, bound: false, staff: false };
    const over = { state: EpochState.EPOCH_STATE_PLANNED, enrolmentClosed: true };
    const open = { state: EpochState.EPOCH_STATE_ENROLMENT_OPEN, enrolmentClosed: false };
    const infoOnly = MyChild.fromPartial({ studentId: 'leo', firstName: 'Leo', infoOnly: true });
    for (const [who, reader, asks] of [
      ['the one who enrolled', family, true],
      ['the mother of a child with a login', { ...family, canAct: false, child: leo }, true],
      ['a child whose parents enrol', { ...family, canAct: false }, true],
      ['she reads a confirmed plan', { ...family, canAct: false, bound: true, child: leo }, true],
      ['the one who is told of the confirmation', { ...family, bound: true }, false],
      ['information only', { ...family, canAct: false, child: infoOnly }, false],
      ['the secretary', { ...family, staff: true }, true],
      ['the coach', { ...family, staff: true, decides: true }, false],
      ['staff who only read', { ...family, canAct: false, staff: true }, false],
    ] as [string, PlanReader, boolean][]) {
      expect(asksWhom(over, reader), who).toBe(asks);
      expect(asksWhom(open, reader), who).toBe(false);
    }
  });

  it('offers no message for information only, to staff, or in a school without messages', async () => {
    const info = MyChild.fromPartial({ studentId: 'leo', firstName: 'Leo', infoOnly: true });
    expect(await show(EnrolledBy.ENROLLED_BY_COACH, { child: info })).toEqual(['plan.readonly.info Leo', '']);
    expect(await show(EnrolledBy.ENROLLED_BY_COACH, { behalf: 'Leo Keller' })).toEqual([
      'plan.readonly.login Leo Keller',
      '',
    ]);
    features = ['epochs'];
    expect(await show(EnrolledBy.ENROLLED_BY_COACH, { child: leo })).toEqual(['plan.readonly.coach', '']);
  });
});
