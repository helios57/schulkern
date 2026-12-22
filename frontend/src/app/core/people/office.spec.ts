import { Component, inject } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { CanMatchFn, Router, Routes, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { NG_GO_RPC_CLIENT, provideNgGoRpc } from 'nggorpc';
import { of } from 'rxjs';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { viewTransport } from '../rpc/view-transport';
import { familyOrBehalf, familyStart, officeOnly, officeStart, teacherOnly, teacherStart } from './office';

@Component({ template: '' })
class Page {}

const { ROLE_GUARDIAN, ROLE_TEACHER, ROLE_SCHOOL_ADMIN } = Role;

/** UJ-11.E50: which page a link opens for a person with several roles, and in which of her views. */
describe('the views of a person with several roles', () => {
  const page = (path: string, guard: CanMatchFn, id = path): Routes[number] => ({
    path,
    pathMatch: 'full',
    canMatch: [guard],
    title: id,
    component: Page,
  });

  async function setUp(...roles: Role[]) {
    TestBed.configureTestingModule({
      providers: [
        provideNgGoRpc(),
        SessionStore,
        provideRouter([
          page('', officeStart, 'office'),
          page('', teacherStart, 'teacher'),
          page('', familyStart, 'family'),
          page('people', officeOnly),
          page('coachees', teacherOnly),
          page('plan', familyOrBehalf),
          { path: '**', redirectTo: '' },
        ]),
      ],
    });
    const store = TestBed.inject(SessionStore);
    // On a deep link the first guard asks WhoAmI.
    store.start = async () => {
      store.me.set({ userId: 'lukas', roles, features: [], gradeLabels: [] } as unknown as WhoAmIResponse);
      return true;
    };
    const harness = await RouterTestingHarness.create();
    const router = TestBed.inject(Router);
    return async (url: string) => {
      await harness.navigateByUrl(url);
      return [router.url, router.routerState.snapshot.root.firstChild!.title, store.view()];
    };
  }

  afterEach(() => sessionStorage.removeItem('schulkern.view'));

  it('opens a page of another view of hers in that view, and the start page in the one she is in', async () => {
    const open = await setUp(ROLE_GUARDIAN, ROLE_TEACHER);
    expect(await open('/')).toEqual(['/', 'teacher', ROLE_TEACHER]);
    expect(await open('/plan')).toEqual(['/plan', 'plan', ROLE_GUARDIAN]);
    expect(await open('/')).toEqual(['/', 'family', ROLE_GUARDIAN]);
    expect(await open('/coachees')).toEqual(['/coachees', 'coachees', ROLE_TEACHER]);
    expect(await open('/')).toEqual(['/', 'teacher', ROLE_TEACHER]);
  });

  it('switches to no view she does not have', async () => {
    const open = await setUp(ROLE_GUARDIAN, ROLE_TEACHER);
    await open('/plan');
    expect(await open('/people')).toEqual(['/', 'family', ROLE_GUARDIAN]);
  });

  it('keeps the view of staff who open the plan of a student they act for', async () => {
    const open = await setUp(ROLE_GUARDIAN, ROLE_TEACHER, ROLE_SCHOOL_ADMIN);
    expect((await open('/plan?student=nora'))[2]).toBe(ROLE_TEACHER);
    expect((await open('/people'))[2]).toBe(ROLE_SCHOOL_ADMIN);
    expect((await open('/plan?student=nora'))[2]).toBe(ROLE_SCHOOL_ADMIN);
    expect((await open('/plan'))[2]).toBe(ROLE_GUARDIAN);
  });

  it('says the view in the requests of a person with several roles only', () => {
    const sent: unknown[] = [];
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        provideNgGoRpc(),
        SessionStore,
        {
          provide: 'transport',
          useFactory: () => {
            const client = inject(NG_GO_RPC_CLIENT);
            const real = client.createTransport.bind(client);
            client.createTransport = () =>
              Object.assign(real(), {
                request: (_s: unknown, _m: unknown, message: unknown) => {
                  sent.push(message);
                  return of({});
                },
              });
            return viewTransport();
          },
        },
      ],
    });
    const store = TestBed.inject(SessionStore);
    const transport = TestBed.inject('transport' as never) as ReturnType<typeof viewTransport>;
    const ask = (roles: Role[]) => {
      store.me.set({ userId: 'lukas', roles } as unknown as WhoAmIResponse);
      transport.request({} as never, {} as never, { studentId: 'mia' } as never);
      return sent.at(-1);
    };
    expect(ask([ROLE_GUARDIAN])).toEqual({ studentId: 'mia' });
    expect(ask([ROLE_GUARDIAN, ROLE_TEACHER])).toEqual({ studentId: 'mia', view: ROLE_TEACHER });
    store.choose(ROLE_GUARDIAN);
    expect(ask([ROLE_GUARDIAN, ROLE_TEACHER])).toEqual({ studentId: 'mia', view: ROLE_GUARDIAN });
  });
});
