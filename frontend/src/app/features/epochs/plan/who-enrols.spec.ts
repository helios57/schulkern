import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { beforeEach, describe, expect, it } from 'vitest';
import { MyChild } from '../../../../gen/schulkern/core/v1/family';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { EnrolledBy } from '../../../../gen/schulkern/epochs/v1/enrolment_rules';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { WhoEnrols } from './who-enrols';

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
    expect((await closed(''))[0]).toBe('plan.closed.staff');
    expect((await closed('lukas'))[0]).toBe('plan.closed.staff');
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
