import { TestBed } from '@angular/core/testing';
import { provideNgGoRpc } from 'nggorpc';
import { EnrolmentStatus, PendingEnrolment } from '../../../../gen/schulkern/epochs/v1/plans';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { planDictionary } from '../plan/plan.i18n';
import { epochsDictionary } from '../epochs.i18n';
import { DecideApi } from './decide.api';
import { DecisionCard } from './decision-card';

describe('the decision card (slice 2D.12)', () => {
  async function render(readOnly: boolean) {
    TestBed.configureTestingModule({ providers: [provideNgGoRpc(), SessionStore, DecideApi] });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    await i18n.register('plan', planDictionary);
    const fixture = TestBed.createComponent(DecisionCard);
    fixture.componentRef.setInput(
      'item',
      PendingEnrolment.fromPartial({
        enrolmentId: 'e1',
        studentName: 'Elin Bucher',
        className: 'OS 7/8',
        coachName: 'Lukas Meier',
        offeringTitle: 'Holzwerkstatt II',
        studentNote: 'Bitte',
        status: EnrolmentStatus.ENROLMENT_STATUS_PENDING,
      }),
    );
    fixture.componentRef.setInput('readOnly', readOnly);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    return (id: string) => el.querySelector(`[data-e2e="${id}"]`);
  }

  it('shows the waiting enrolment with the note, and offers no action to a reader', async () => {
    const at = await render(true);
    expect(at('decide.student')!.textContent).toContain('Elin Bucher');
    expect(at('decide.note')!.textContent).toContain('Bitte');
    expect(at('decide.accept')).toBeNull();
    expect(at('decide.reject')).toBeNull();
    expect(at('decide.comment')).toBeNull();
  });

  it('offers accept and reject to the one who decides', async () => {
    const at = await render(false);
    expect(at('decide.accept')).not.toBeNull();
    expect(at('decide.reject')).not.toBeNull();
  });
});
