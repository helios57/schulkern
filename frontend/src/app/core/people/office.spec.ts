import { Component, EnvironmentInjector } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { CanMatchFn, Router, Routes, provideRouter } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { GrpcError, GrpcStatus, NG_GO_RPC_CLIENT, provideNgGoRpc } from 'nggorpc';
import { Observable, of, throwError } from 'rxjs';
import { Role, WhoAmIResponse } from '../../../gen/schulkern/core/v1/session';
import { SessionStore } from '../rpc/session.store';
import { sendView } from '../rpc/view';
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
          ...['search', 'completions', 'report', 'reflections'].map((p) => page(`plan/${p}`, familyOrBehalf)),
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

  /** Another view chosen in the account menu, as Shell.choose does it. */
  async function choose(role: Role) {
    const [store, router] = [TestBed.inject(SessionStore), TestBed.inject(Router)];
    const info = { viewBefore: store.view() };
    store.choose(role);
    await router.navigateByUrl(router.url.split('?')[0]!, { onSameUrlNavigation: 'reload', info });
    return [router.url, store.view()];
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

  it('does not switch her back when she has just chosen her view on a page of the other one', async () => {
    const open = await setUp(ROLE_GUARDIAN, ROLE_TEACHER);
    expect(await open('/coachees')).toEqual(['/coachees', 'coachees', ROLE_TEACHER]);
    expect(await choose(ROLE_GUARDIAN)).toEqual(['/', ROLE_GUARDIAN]);
    // A link does, as before.
    expect((await open('/coachees'))[2]).toBe(ROLE_TEACHER);
  });

  it.each(['completions', 'report', 'reflections'])(
    'takes the own child along into no view as staff (from /plan/%s), and a student she acts for into the next one',
    async (tab) => {
      const open = await setUp(ROLE_GUARDIAN, ROLE_TEACHER, ROLE_SCHOOL_ADMIN);
      TestBed.inject(SessionStore).choose(ROLE_GUARDIAN);
      expect((await open(`/plan/${tab}?student=mia`))[2]).toBe(ROLE_GUARDIAN);
      expect(await choose(ROLE_TEACHER)).toEqual(['/', ROLE_TEACHER]);
      await open(`/plan/${tab}?student=nora`);
      expect(await choose(ROLE_SCHOOL_ADMIN)).toEqual([`/plan/${tab}?student=nora`, ROLE_SCHOOL_ADMIN]);
      expect(await choose(ROLE_GUARDIAN)).toEqual([`/plan/${tab}`, ROLE_GUARDIAN]);
    },
  );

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
    expect((await open('/plan/search?q=holz'))[0]).toBe('/plan/search?q=holz&student=nora');
    // Out of the area and back without naming her: her own child's plan, in the family's view.
    await open('/people');
    expect(await open('/plan')).toEqual(['/plan', 'plan', ROLE_GUARDIAN]);
  });

  it.each([ROLE_TEACHER, ROLE_SCHOOL_ADMIN])(
    'keeps the student while staff search and filter (role %s)',
    async (role) => {
      const open = await setUp(role);
      await open('/plan?student=nora');
      expect(await open('/plan/search')).toEqual(['/plan/search?student=nora', 'plan/search', role]);
      // Every letter of a search is a new address that names only the filters.
      for (const q of ['h', 'ho'])
        expect((await open(`/plan/search?q=${q}`))[0]).toBe(`/plan/search?q=${q}&student=nora`);
      expect((await open('/plan'))[0]).toBe('/plan?student=nora');
      expect((await open('/plan?student=jonas'))[0]).toBe('/plan?student=jonas');
      // Without a student the page is a family's.
      await open('/');
      expect((await open('/plan/search'))[0]).toBe('/');
    },
  );

  describe('sendView', () => {
    const withField = { name: 'GetPlan', requestType: { create: () => ({ studentId: '', view: undefined }) } };
    const without = { name: 'ListEpochs', requestType: { create: () => ({ yearId: '' }) } };

    function transportOf(answer: () => Observable<unknown> = () => of({})) {
      const sent: unknown[] = [];
      TestBed.configureTestingModule({ providers: [provideRouter([]), provideNgGoRpc(), SessionStore] });
      const client = TestBed.inject(NG_GO_RPC_CLIENT);
      const create = client.createTransport.bind(client);
      client.createTransport = () =>
        Object.assign(create(), {
          request: (_service: unknown, _method: unknown, message: unknown) => {
            sent.push(message);
            return answer();
          },
        });
      sendView(client, TestBed.inject(EnvironmentInjector));
      const transport = client.createTransport();
      const store = TestBed.inject(SessionStore);
      const ask = (method: unknown, message: object) => {
        const call = transport.request({ fullName: 'epochs.PlanService' } as never, method as never, message as never);
        (call as Observable<unknown>).subscribe({ error: () => undefined });
        return sent.at(-1);
      };
      const be = (...roles: Role[]) => store.me.set({ userId: 'lukas', roles } as unknown as WhoAmIResponse);
      return { store, ask, be };
    }

    it('says the view in every request that has the field, for a person with several roles only', () => {
      const { store, ask, be } = transportOf();
      be(ROLE_GUARDIAN);
      expect(ask(withField, { studentId: 'mia' })).toEqual({ studentId: 'mia' });
      be(ROLE_GUARDIAN, ROLE_TEACHER);
      expect(ask(withField, { studentId: 'mia' })).toEqual({ studentId: 'mia', view: ROLE_TEACHER });
      store.choose(ROLE_GUARDIAN);
      expect(ask(withField, { studentId: 'mia' })).toEqual({ studentId: 'mia', view: ROLE_GUARDIAN });
      expect(ask(withField, { view: ROLE_TEACHER })).toEqual({ view: ROLE_TEACHER });
      expect(ask(without, { yearId: 'y' })).toEqual({ yearId: 'y' });
    });

    it('takes a field the request does not have for an error in development', () => {
      const { ask, be } = transportOf();
      be(ROLE_TEACHER);
      expect(() => ask(without, { yearId: 'y', view: ROLE_TEACHER })).toThrow(
        'ListEpochs: the request has no field view',
      );
    });

    it('asks again who she is when the server refuses the view', () => {
      const refused = new GrpcError(GrpcStatus.PERMISSION_DENIED, 'view');
      const { store, ask, be } = transportOf(() => throwError(() => refused));
      be(ROLE_GUARDIAN, ROLE_TEACHER);
      const refresh = vi.spyOn(store, 'refresh').mockResolvedValue();
      ask(withField, { studentId: 'mia' });
      expect(refresh).toHaveBeenCalledTimes(1);
    });
  });
});
