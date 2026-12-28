import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of } from 'rxjs';
import { Role } from '../../../../gen/schulkern/core/v1/session';
import { CancelOfferingRequest, CancelOfferingResponse } from '../../../../gen/schulkern/epochs/v1/catalog';
import { Offering, OfferingStatus } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { SessionStore } from '../../../core/rpc/session.store';
import { epochsDictionary } from '../epochs.i18n';
import { modulesDictionary } from '../plan/plan.i18n';
import { ModulesApi } from '../teacher/modules.api';
import { OfferingEditPage } from '../teacher/offering-edit.page';
import { CancelPanel } from './cancel-panel';
import { KindsApi } from './kinds.api';

const offering = Offering.fromPartial({
  id: 'o',
  moduleId: 'm',
  moduleTitle: 'Töpfern',
  status: OfferingStatus.OFFERING_STATUS_RELEASED,
  editable: true,
  teacherNames: ['Ruth Amsler'],
  fields: { epochId: 'e', weekday: 1, firstWindow: 1, lastWindow: 1 },
});

type Method = { name: string; responseType: { fromPartial(value: object): unknown } };

/** The teacher of an offering, who is asked for a reason for every maximum; `held` is what the server says of the way its cancel goes. It counts no enrolments. */
async function teacher(held: boolean, confirmed = 0) {
  const sent: CancelOfferingRequest[] = [];
  const answers: Record<string, object> = {
    GetOffering: { offering },
    UpdateOffering: { offering, warnings: ['CAPACITY'], effect: { confirmed } },
    GetModule: { module: { id: 'm', title: 'Töpfern', workloadTenths: 20 } },
  };
  const transport = {
    request: (_service: unknown, method: Method, request: CancelOfferingRequest) => {
      if (method.name !== 'CancelOffering') return of(method.responseType.fromPartial(answers[method.name] ?? {}));
      sent.push(request);
      const waits = request.preview || (held && request.onlyIfEmpty);
      const cancelled = { ...offering, status: OfferingStatus.OFFERING_STATUS_CANCELLED };
      return of(
        CancelOfferingResponse.fromPartial({
          held,
          requested: held && !waits,
          offering: held || waits ? offering : cancelled,
        }),
      );
    },
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: SessionStore, useValue: { view: () => Role.ROLE_TEACHER, me: () => null } },
      ModulesApi,
      KindsApi,
      { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { paramMap: convertToParamMap({ id: 'm' }), queryParamMap: convertToParamMap({ offering: 'o' }) },
        },
      },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.register('epochs', epochsDictionary);
  await i18n.register('modules', modulesDictionary);
  return sent;
}

function page(fixture: { nativeElement: HTMLElement; whenStable(): Promise<unknown>; detectChanges(): void }) {
  const find = <T extends HTMLElement>(name: string) => fixture.nativeElement.querySelector<T>(`[data-e2e="${name}"]`);
  const settle = async () => {
    for (let tick = 0; tick < 10; tick++) await Promise.resolve();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  return {
    find,
    settle,
    click: async (name: string) => {
      find(name)!.click();
      await settle();
    },
  };
}

// REQ-CUST-SAFE-012: to a teacher from whom a child is kept every cancel goes as a request, also of an offering in which she reads nobody.
describe('the cancel of an offering that counts nobody', () => {
  it('asks for the reason of the request when the server says it goes that way', async () => {
    const sent = await teacher(true);
    const fixture = TestBed.createComponent(CancelPanel);
    fixture.componentRef.setInput('offering', offering);
    fixture.componentRef.setInput('cancelled', () => undefined);
    const at = page(fixture);
    await at.settle();
    await at.click('cancel.open');
    expect(at.find('cancel.requestInfo')).not.toBeNull();
    await at.click('cancel.confirm');
    expect(at.find('cancel.reasonMissing')).not.toBeNull();
    expect(sent).toHaveLength(1);
    const reason = at.find<HTMLInputElement>('cancel.reason')!;
    reason.value = 'Krank';
    reason.dispatchEvent(new Event('input'));
    await at.click('cancel.confirm');
    expect(sent.at(-1)!.overrideReason).toBe('Krank');
    expect(at.find('cancel.requested')).not.toBeNull();
  });

  it('opens the request on the page of the offering, and the plain confirmation for everybody else', async () => {
    for (const held of [true, false]) {
      TestBed.resetTestingModule();
      await teacher(held);
      const at = page(TestBed.createComponent(OfferingEditPage));
      await at.settle();
      await at.click('offeringEdit.cancelOffering.open');
      await at.settle();
      expect(at.find('cancel.requestInfo') !== null).toBe(held);
      expect(at.find('offeringEdit.cancelOffering.confirm') !== null).toBe(!held);
    }
  });
});

// REQ-CUST-SAFE-012: the server asks her for a reason for every lower maximum; that too many are confirmed is said only where her numbers say so.
describe('the reason for fewer places', () => {
  it('names the confirmed students only where they are more than the places', async () => {
    for (const confirmed of [3, 9]) {
      TestBed.resetTestingModule();
      await teacher(true, confirmed);
      const at = page(TestBed.createComponent(OfferingEditPage));
      await at.settle();
      const max = at.find<HTMLInputElement>('offeringEdit.max')!;
      max.value = '8';
      max.dispatchEvent(new Event('input'));
      await at.settle();
      expect(at.find('offeringEdit.capacity.reason')).not.toBeNull();
      expect(at.find('offeringEdit.capacity.text')!.textContent).toContain(
        confirmed > 8 ? '9 sind schon bestätigt' : 'Weniger Plätze brauchen hier eine Begründung.',
      );
      expect(at.find('offeringEdit.capacity.help') !== null).toBe(confirmed > 8);
    }
  });
});
