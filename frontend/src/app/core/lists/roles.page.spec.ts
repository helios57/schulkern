import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { ContactRole, GetContactRolesResponse, RoleHolder } from '../../../gen/schulkern/core/v1/lists';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { I18n } from '../i18n/i18n';
import { SessionStore } from '../rpc/session.store';
import { settingsDictionary } from '../settings/settings.i18n';
import { ListsApi } from './lists.api';
import { listsDictionary } from './lists.i18n';
import { RolesPage } from './roles.page';

// REQ-CUST-GOV-051, -050; UJ-17.S124, E123, E124.
describe('the roles of the contact persons', () => {
  const start = {
    roles: [
      { id: 'm', name: 'Mutter', people: 2 },
      { id: 'v', name: 'Vater', people: 1 },
      { id: 'b', name: 'Beistand', people: 0 },
    ],
    severalSites: true,
    version: 4n,
  };

  async function render(role = Role.ROLE_SCHOOL_ADMIN) {
    let state = GetContactRolesResponse.fromPartial(start);
    let refuse: Error | null = null;
    const saves: [bigint, string[]][] = [];
    const settings: [bigint, boolean][] = [];
    const answer = () => (refuse ? Promise.reject(refuse) : Promise.resolve());
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: SessionStore, useValue: { view: signal(role) } },
        {
          provide: ListsApi,
          useValue: {
            roles: () => Promise.resolve(state),
            saveRoles: (v: bigint, roles: ContactRole[]) => {
              saves.push([v, roles.map((r) => `${r.id}=${r.name}`)]);
              return answer();
            },
            holders: (id: string) =>
              Promise.resolve(
                Array.from({ length: id === 'v' ? 1 : 12 }, (_, i) =>
                  RoleHolder.fromPartial({
                    studentId: `s${i}`,
                    studentName: 'Mael Wyss',
                    contactId: 'c',
                    name: 'Reto Wyss',
                  }),
                ),
              ),
            saveSettings: (v: bigint, own: boolean) => {
              settings.push([v, own]);
              return answer();
            },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('lists', listsDictionary);
    await i18n.register('settings', settingsDictionary);
    const fixture = TestBed.createComponent(RolesPage);
    await fixture.whenStable();
    const el: HTMLElement = fixture.nativeElement;
    const all = (id: string) => [...el.querySelectorAll<HTMLInputElement>(`[data-e2e="${id}"]`)];
    const names = () => all('lists.role.name').map((i) => i.value);
    const text = (id: string) => all(id).map((e) => e.textContent!.trim());
    const click = async (id: string, i = 0) => {
      all(id)[i]!.click();
      await fixture.whenStable();
    };
    const type = async (i: number, name: string) => {
      const input = all('lists.role.name')[i]!;
      input.value = name;
      input.dispatchEvent(new Event('input'));
      await fixture.whenStable();
    };
    return {
      all,
      names,
      text,
      click,
      type,
      saves,
      settings,
      become: (next: object) => (state = GetContactRolesResponse.fromPartial({ ...start, ...next })),
      refuse: (error: Error | null) => (refuse = error),
    };
  }

  it('sends the whole list in its order with the version it was opened on', async () => {
    const p = await render(Role.ROLE_SECRETARY);
    expect(p.text('lists.role.people')).toEqual(['2 Personen', '1 Person', '0 Personen']);
    expect(p.all('lists.children.form')).toHaveLength(0);
    await p.click('lists.roles.add');
    await p.type(3, 'Grossmutter');
    await p.click('lists.role.up', 2);
    await p.click('lists.role.remove', 3);
    p.become({ version: 5n, roles: [{ id: 'm', name: 'Mutter' }] });
    await p.click('lists.roles.save');
    expect(p.saves).toEqual([[4n, ['m=Mutter', 'v=Vater', '=Grossmutter']]]);
    expect(p.text('lists.roles.saved')).toEqual(['Gespeichert']);
    expect(p.names()).toEqual(['Mutter']);
    // Another change takes the note away, and the next save sends the new version.
    await p.type(0, 'Mama');
    expect(p.text('lists.roles.saved')).toEqual(['']);
    await p.click('lists.roles.save');
    expect(p.saves[1]).toEqual([5n, ['m=Mama']]);
  });

  it('says next to the field what is wrong and saves nothing', async () => {
    const p = await render();
    await p.type(1, ' ');
    await p.type(2, 'MUTTER ');
    await p.click('lists.roles.save');
    expect(p.text('lists.role.error')).toEqual(['Der Name fehlt.', 'Diese Rolle steht schon in der Liste.']);
    expect(p.all('lists.roles.failed.go')).toHaveLength(1);
    expect(p.saves).toEqual([]);
  });

  it('puts a role back that people have, and keeps the rest as typed', async () => {
    const p = await render();
    await p.type(2, 'Beistandsperson');
    await p.click('lists.role.remove', 1);
    p.refuse(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'role_in_use:1:Vater'));
    await p.click('lists.roles.save');
    expect(p.names()).toEqual(['Mutter', 'Vater', 'Beistandsperson']);
    expect(p.text('lists.roles.failed')[0]).toContain('1 Person hat die Rolle «Vater». Gib ihr zuerst eine andere.');
    // Who it is, with the way to the child; the rest in a number.
    expect(p.text('lists.roles.holder')).toEqual(['Reto Wyss, bei Mael Wyss']);
    expect(p.all('lists.roles.holder')[0]!.getAttribute('href')).toBe('/people/s0');
    p.refuse(new Error('offline'));
    await p.click('lists.roles.save');
    expect(p.text('lists.roles.failed')[0]).toContain('Bitte nochmals versuchen.');
    expect(p.all('lists.roles.holders')).toHaveLength(0);
    await p.click('lists.role.remove', 0);
    p.refuse(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'role_in_use:12:Mutter'));
    await p.click('lists.roles.save');
    expect(p.text('lists.roles.holder')).toHaveLength(10);
    expect(p.text('lists.roles.holders')[0]).toContain('und 2 weitere');
  });

  it('keeps what was typed when somebody else saved, until she loads the new state', async () => {
    const p = await render();
    await p.type(0, 'Mama');
    p.become({ version: 5n, roles: [...start.roles, { id: 'g', name: 'Gotte' }] });
    p.refuse(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    for (let i = 0; i < 2; i++) await p.click('lists.roles.save');
    expect(p.saves.map((s) => s[0])).toEqual([4n, 4n]);
    expect(p.names()[0]).toBe('Mama');
    p.refuse(null);
    await p.click('lists.roles.failed.reload');
    expect(p.names()).toEqual(['Mutter', 'Vater', 'Beistand', 'Gotte']);
    expect(p.text('lists.roles.failed')).toEqual([]);
  });

  it('lets the school admin alone set who sees which children, without touching the names being typed', async () => {
    const p = await render();
    await p.type(0, 'Mama');
    await p.click('lists.children.own');
    p.become({ version: 5n, teachersOwnSite: true });
    await p.click('lists.children.save');
    expect(p.settings).toEqual([[4n, true]]);
    expect(p.text('lists.children.saved')).toEqual(['Gespeichert']);
    expect(p.names()[0]).toBe('Mama');
    await p.click('lists.roles.save');
    expect(p.saves[0]![0]).toBe(5n);
    TestBed.resetTestingModule();
  });
});
