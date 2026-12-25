import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { Router, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT } from 'nggorpc';
import { NEVER, defer, of, throwError } from 'rxjs';
import { Person, PersonKind, SetStudentLevelRequest } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PickupApi } from '../family/pickup.api';
import { I18n } from '../i18n/i18n';
import { EventStream } from '../rpc/events';
import { SessionStore } from '../rpc/session.store';
import { ListsApi } from '../lists/lists.api';
import { PeopleApi } from './people.api';
import { peopleDictionary } from './people.i18n';
import { PersonEditPage } from './person-edit.page';
import { PersonPage } from './person.page';

// UJ-17.S101: the page *Stufe ändern* saves the level and leads back to the person page, which says how many enrolments stay
// in the old time grid.
describe('the enrolments that stay after a level was changed', () => {
  async function open(url: string) {
    const answers: Record<string, (request: unknown) => unknown> = {
      GetPerson: (request) => ({
        person: Person.fromPartial({
          id: (request as { id: string }).id,
          kind: PersonKind.PERSON_KIND_STUDENT,
          level: { levelId: 'l1', name: 'Primarschule', gradeLevelId: 'l1', gradeLevelName: 'Primarschule' },
        }),
      }),
      GetSchoolSettings: () => ({
        settings: {
          levels: [
            { id: 'l1', name: 'Primarschule' },
            { id: 'l2', name: 'Orientierungsschule' },
          ],
        },
      }),
      ListYearStudents: () => {
        throw new GrpcError(GrpcStatus.NOT_FOUND, 'year'); // no school year is in preparation
      },
      SetStudentLevel: (request) => {
        // The question before the save gets no answer.
        if ((request as SetStudentLevelRequest).preview) throw new GrpcError(GrpcStatus.UNAVAILABLE, 'gone');
        return { level: undefined, oldGridEnrolments: 2 };
      },
    };
    const answer = (method: string, request: unknown) => {
      try {
        return of(answers[method]?.(request) ?? {});
      } catch (error) {
        return throwError(() => error);
      }
    };
    const transport = {
      request: (_: unknown, method: { name: string }, request: unknown) => defer(() => answer(method.name, request)),
    };
    TestBed.configureTestingModule({
      providers: [
        ListsApi,
        PeopleApi,
        {
          provide: SessionStore,
          useValue: {
            view: signal(Role.ROLE_SCHOOL_ADMIN),
            features: signal(['epochs']),
            me: signal({ today: { year: 2027, month: 1, day: 11 } }),
          },
        },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => transport } },
        { provide: EventStream, useValue: { of: () => NEVER, snapshots: NEVER } },
        { provide: PickupApi, useValue: { changes: signal(0), restrictions: async () => [] } },
        provideRouter([
          { path: 'people/:id', component: PersonPage },
          { path: 'people/:id/edit', component: PersonEditPage },
        ]),
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('people', peopleDictionary);
    const harness = await RouterTestingHarness.create(url);
    const settle = async () => {
      for (let turn = 0; turn < 10; turn++) await harness.fixture.whenStable();
    };
    await settle();
    const all = (id: string) =>
      [...harness.fixture.nativeElement.querySelectorAll(`[data-e2e="${id}"]`)] as HTMLElement[];
    return { harness, settle, all, text: (id: string) => all(id)[0]?.textContent?.trim() ?? '' };
  }

  it('says that the number is unknown, hands over the one of the save, and never shows it for the next person', async () => {
    const page = await open('/people/lea/edit?stufe=1');
    page.all('level.option')[1]!.click();
    await page.settle();
    expect(page.text('level.stay')).toBe(TestBed.inject(I18n).t('people.level.stay.unknown'));

    page.all('level.save')[0]!.click();
    await page.settle();
    expect(TestBed.inject(Router).url).toBe('/people/lea');
    expect(page.text('level.stayed')).toContain('2');

    await page.harness.navigateByUrl('/people/tim');
    await page.settle();
    expect(page.text('level.line')).toContain('Primarschule');
    expect(page.text('level.stayed')).toBe('');
  });
});
