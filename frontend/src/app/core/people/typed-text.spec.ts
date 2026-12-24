import { Type, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { BehaviorSubject, NEVER } from 'rxjs';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { expect, it } from 'vitest';
import { GetCoachingResponse, Person, PersonKind, PersonStatus } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PickupApi } from '../family/pickup.api';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { ClassesPage } from './classes.page';
import { PeopleApi } from './people.api';
import { peopleDictionary } from './people.i18n';
import { PersonPage } from './person.page';

// What is typed for one person never stands under the next one the page shows: it could be sent to the wrong person.

const params = new BehaviorSubject(convertToParamMap({ id: 'mirjam' }));

async function render(page: Type<unknown>, api: object) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ActivatedRoute, useValue: { paramMap: params, snapshot: { queryParamMap: convertToParamMap({}) } } },
      { provide: PeopleApi, useValue: { changes: signal(0), ...api } },
      {
        provide: SessionStore,
        useValue: { features: () => [], view: () => Role.ROLE_SCHOOL_ADMIN, me: () => null },
      },
      {
        provide: NG_GO_RPC_CLIENT,
        useValue: { createTransport: () => ({ request: () => NEVER }), connectionState$: NEVER },
      },
      { provide: EventStream, useValue: { of: () => NEVER, snapshots: NEVER } },
      { provide: PickupApi, useValue: { changes: signal(0), restrictions: async () => [] } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('people', peopleDictionary);
  const fixture = TestBed.createComponent(page);
  const settle = async () => {
    for (let turn = 0; turn < 10; turn++) await fixture.whenStable();
  };
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  const type = async (id: string, text: string) => {
    const field = all(id)[0] as HTMLInputElement;
    field.value = text;
    field.dispatchEvent(new Event('input'));
    await settle();
  };
  return { all, settle, type, typed: (id: string) => (all(id)[0] as HTMLInputElement).value };
}

it('drops the corrected email address when a link opens the next person', async () => {
  const person = (id: string) =>
    Person.fromPartial({
      id,
      firstName: id,
      kind: PersonKind.PERSON_KIND_GUARDIAN,
      email: `${id}@example.ch`,
      account: { status: PersonStatus.PERSON_STATUS_UNDELIVERABLE },
    });
  const p = await render(PersonPage, {
    personAndPlan: (id: string) => Promise.resolve({ person: person(id), plan: undefined }),
  });
  await p.type('people.person.newEmail', 'mirjam.neu@example.ch');
  expect(p.typed('people.person.newEmail')).toBe('mirjam.neu@example.ch');
  params.next(convertToParamMap({ id: 'sandra' }));
  await p.settle();
  expect(p.typed('people.person.newEmail')).toBe('');
});

it('drops the message to the families when another coach is chosen', async () => {
  const p = await render(ClassesPage, {
    coaching: () =>
      Promise.resolve(
        GetCoachingResponse.fromPartial({
          coaches: [
            { userId: 'lukas', name: 'Lukas Meier' },
            { userId: 'petra', name: 'Petra Lang' },
          ],
          coachees: ['lukas', 'petra'].map((coachUserId) => ({
            studentId: `of-${coachUserId}`,
            name: 'Nora Keller',
            coachUserId,
          })),
        }),
      ),
  });
  await p.type('people.classes.message', 'Lukas Meier ist bis Ostern weg.');
  p.all('people.classes.coach')[1]!.click();
  await p.settle();
  expect(p.typed('people.classes.message')).toBe('');
});
