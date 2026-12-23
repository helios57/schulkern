import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Person, SetRolesRequest } from '../../../gen/schulkern/core/v1/people';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { PeopleApi } from './people.api';
import { StaffRoles, termsOf } from './staff-roles';

@Component({
  selector: 'sk-test-page',
  imports: [StaffRoles],
  template: `<sk-staff-roles [person]="person()" [office]="true" [admin]="admin()" [own]="own()" [left]="left()" />`,
})
class TestPage {
  readonly person = signal(petra('TEACHER', 'Lang'));
  readonly admin = signal(true);
  readonly own = signal(false);
  readonly left = signal(false);
}

function petra(state: string, lastName: string): Person {
  return Person.fromPartial({
    id: 'petra',
    firstName: 'Petra',
    lastName,
    coachees: 9,
    roles: [Role.ROLE_TEACHER],
    rolesState: state,
    roleTerms: [
      { role: Role.ROLE_TEACHER },
      {
        role: Role.ROLE_CARE_STAFF,
        from: { year: 2027, month: 2, day: 1 },
        until: { year: 2027, month: 3, day: 31 },
      },
    ],
  });
}

// REQ-CUST-GOV-066; UJ-11.S61, E60, E62.
describe('StaffRoles', () => {
  async function render() {
    const calls: SetRolesRequest[] = [];
    let refuse: Error | null = null;
    TestBed.configureTestingModule({
      providers: [
        {
          provide: I18n,
          useValue: { t: (k: string, p?: object) => k.replace('people.', '') + (p ? JSON.stringify(p) : '') },
        },
        {
          provide: PeopleApi,
          useValue: {
            setRoles: (r: SetRolesRequest) => {
              calls.push(r);
              return refuse ? Promise.reject(refuse) : Promise.resolve();
            },
          },
        },
      ],
    });
    const fixture = TestBed.createComponent(TestPage);
    await fixture.whenStable();
    const at = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLInputElement>(`[data-e2e="people.${id}"]`);
    const click = async (id: string) => {
      at(id)!.click();
      await fixture.whenStable();
    };
    const type = async (id: string, text: string) => {
      const box = at(id)!;
      box.value = text;
      box.dispatchEvent(new Event('input'));
      await fixture.whenStable();
    };
    return {
      at,
      click,
      type,
      calls,
      page: fixture.componentInstance,
      fixture,
      refuse: (e: Error | null) => (refuse = e),
    };
  }

  it('lists the roles with their days and sends the whole set with the state it was opened with', async () => {
    const p = await render();
    const text = p.at('person.roles')!.textContent;
    expect(text).toContain('role.coachOf{"n":9}');
    expect(text).toContain('role.span{"from":"01.02.2027","until":"31.03.2027"}');
    expect(text).toContain('role.later');
    await p.click('person.roles.edit');
    expect(p.at(`roles.from-${Role.ROLE_CARE_STAFF}`)!.value).toBe('01.02.2027');
    const group = p.at(`roles.from-${Role.ROLE_CARE_STAFF}`)!.closest('[role=group]')!;
    expect(group.getAttribute('aria-label')).toBe('roles.days{"role":"shell.role.CARE_STAFF"}');
    expect(group.querySelectorAll('input')).toHaveLength(2);
    // Somebody else's change arrives live: what is typed stays, and the state sent is the one of the opening.
    await p.type(`roles.until-${Role.ROLE_CARE_STAFF}`, '30.04.2027');
    p.page.person.set(petra('TEACHER,SECRETARY', 'Lang-Muster'));
    await p.fixture.whenStable();
    await p.click(`roles.role-${Role.ROLE_SECRETARY}`);
    await p.click('roles.save');
    expect(p.calls).toHaveLength(1);
    expect(p.calls[0]!.seen).toBe('TEACHER');
    expect(p.calls[0]!.terms).toEqual([
      { role: Role.ROLE_TEACHER, from: undefined, until: undefined },
      { role: Role.ROLE_SECRETARY, from: undefined, until: undefined },
      {
        role: Role.ROLE_CARE_STAFF,
        from: { year: 2027, month: 2, day: 1 },
        until: { year: 2027, month: 4, day: 30 },
      },
    ]);
    expect(p.at('roles.save')).toBeNull();
  });

  it('keeps the form when saving is refused, and says why', async () => {
    const p = await render();
    await p.click('person.roles.edit');
    await p.type(`roles.from-${Role.ROLE_CARE_STAFF}`, '31.02.2027');
    await p.click('roles.save');
    expect(p.calls).toHaveLength(0);
    expect(p.at('roles.problem')!.textContent).toBe('roles.error.from');
    await p.type(`roles.from-${Role.ROLE_CARE_STAFF}`, '1.2.2027');
    await p.type(`roles.until-${Role.ROLE_TEACHER}`, 'bald');
    await p.click('roles.save');
    expect(p.at('roles.problem')!.textContent).toBe('roles.error.until');
    expect(p.at('roles.keeps')).not.toBeNull();
    // Both roles have a last day: the form says that the access ends with the last one.
    expect(p.at('roles.ends')!.textContent).toBe('roles.ends');
    await p.type(`roles.until-${Role.ROLE_TEACHER}`, '');
    expect(p.at('roles.keeps')).toBeNull();
    expect(p.at('roles.ends')).toBeNull();
    for (const [error, shown] of [
      [new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'last_admin'), 'roles.error.lastAdmin'],
      [new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'roles_gap'), 'roles.error.gap'],
      [new GrpcError(GrpcStatus.UNAVAILABLE, 'gone'), 'person.actionFailed'],
    ] as const) {
      p.refuse(error);
      await p.click('roles.save');
      expect(p.at('roles.problem')!.textContent).toBe(shown);
    }
    // The same content is the same command; the step-up that was closed leaves the form as it is.
    expect(new Set(p.calls.map((c) => c.idempotencyKey)).size).toBe(1);
    p.refuse(new StepUpCancelled());
    await p.click('roles.save');
    expect(p.at('roles.problem')).toBeNull();
    // Changed meanwhile: only the new state can be saved.
    p.refuse(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    await p.click('roles.save');
    expect(p.at('roles.stale')).not.toBeNull();
    expect(p.at('roles.save')!.disabled).toBe(true);
    p.page.person.set(petra('TEACHER,SECRETARY', 'Lang'));
    await p.fixture.whenStable();
    await p.click('roles.loadNew');
    p.refuse(null);
    await p.click('roles.save');
    expect(p.calls.at(-1)!.seen).toBe('TEACHER,SECRETARY');
  });

  it('leaves three roles to the school admin, and her own to nobody', async () => {
    const p = await render();
    p.page.admin.set(false);
    await p.fixture.whenStable();
    await p.click('person.roles.edit');
    const locked = [Role.ROLE_SCHOOL_ADMIN, Role.ROLE_FINANCE_ADMIN, Role.ROLE_DPO_AUDITOR];
    for (const role of locked) {
      expect(p.at(`roles.role-${role}`)!.disabled).toBe(true);
      expect(p.at(`roles.adminOnly-${role}`)!.textContent).toContain('{"role":"shell.role.SCHOOL_ADMIN"}');
    }
    expect(p.at(`roles.role-${Role.ROLE_CARE_STAFF}`)!.disabled).toBe(false);
    await p.click(`roles.role-${Role.ROLE_TEACHER}`);
    await p.click(`roles.role-${Role.ROLE_CARE_STAFF}`);
    expect(p.at('roles.none')).not.toBeNull();
    expect(p.at('roles.save')!.disabled).toBe(true);
    await p.click('roles.cancel');
    p.page.left.set(true);
    await p.fixture.whenStable();
    expect(p.at('person.roles.edit')).toBeNull();
    p.page.admin.set(true);
    p.page.own.set(true);
    await p.fixture.whenStable();
    expect(p.at('person.roles.edit')).toBeNull();
  });

  it('reads the typed days', () => {
    expect(termsOf(new Map([[Role.ROLE_TEACHER, { from: '', until: '31.03.2027' }]]))).toEqual([
      { role: Role.ROLE_TEACHER, from: undefined, until: { year: 2027, month: 3, day: 31 } },
    ]);
    expect(termsOf(new Map([[Role.ROLE_TEACHER, { from: 'morgen', until: '' }]]))).toBe('people.roles.error.from');
  });
});
