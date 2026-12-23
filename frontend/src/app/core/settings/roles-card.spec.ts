import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { SaveSchoolSettingsRequest } from '../../../gen/schulkern/core/v1/settings';
import { RolesCard, refusedName } from './roles-card';
import { SettingsApi } from './settings.api';

// REQ-CUST-GOV-066; UJ-11.S60.
describe('RolesCard', () => {
  it('saves the names whole, shows a refusal beside its field and keeps what is typed of a stale save', async () => {
    const settings = signal({ version: 1n, roleNames: [{ role: 'CARE_STAFF', name: 'Hort' }] });
    const sent: Record<string, string>[] = [];
    let refuse: Error | null = new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'role_name_taken:CARE_STAFF:TEACHER');
    const api = {
      settings,
      save: (request: Omit<SaveSchoolSettingsRequest, 'expectedVersion'>) => {
        const section = request.section;
        if (section?.$case === 'roleNames')
          sent.push(Object.fromEntries(section.roleNames.names.map((n) => [n.role, n.name])));
        return refuse ? Promise.reject(refuse) : Promise.resolve({ savedAt: new Date('2027-01-11T08:00:00Z') });
      },
    };
    TestBed.configureTestingModule({ providers: [{ provide: SettingsApi, useValue: api }] });
    const fixture = TestBed.createComponent(RolesCard);
    const find = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLInputElement>(`[data-e2e="settings.roles.${id}"]`);
    const click = async (id: string) => {
      find(id)!.click();
      await fixture.whenStable();
    };
    const type = async (text: string) => {
      find('name.CARE_STAFF')!.value = text;
      find('name.CARE_STAFF')!.dispatchEvent(new Event('input'));
      await fixture.whenStable();
    };
    await fixture.whenStable();
    expect(find('row.CARE_STAFF')!.textContent).toContain('Hort');
    await click('edit');
    await type('Lehrperson');
    await click('save');
    expect(sent[0]).toMatchObject({ CARE_STAFF: 'Lehrperson', TEACHER: '' });
    expect(find('refused')).not.toBeNull();
    await type(' Hort-Team ');
    expect(find('refused')).toBeNull();
    refuse = new GrpcError(GrpcStatus.UNAVAILABLE, 'gone');
    await click('save');
    expect(find('failed')).not.toBeNull();
    refuse = new GrpcError(GrpcStatus.ABORTED, 'stale');
    await click('save');
    expect(find('stale')).not.toBeNull();
    expect(find('name.CARE_STAFF')!.value).toBe(' Hort-Team ');
    expect(find('save')!.disabled).toBe(true);
    await click('loadNew');
    expect(find('name.CARE_STAFF')!.value).toBe('Hort');
    refuse = null;
    await click('save');
    expect(sent.at(-1)).toMatchObject({ CARE_STAFF: 'Hort' });
    expect(find('edit')).not.toBeNull();
    await click('edit');
    await click('cancel');
    expect(find('save')).toBeNull();
  });

  it('knows what the server refuses', () => {
    expect(refusedName('role_name_long:TEACHER')).toEqual({ role: 'TEACHER', key: 'settings.roles.error.long' });
    expect(refusedName('role_name:X')).toEqual({ role: 'X', key: 'settings.roles.error.bad' });
    expect(refusedName('name')).toBeNull();
  });
});
