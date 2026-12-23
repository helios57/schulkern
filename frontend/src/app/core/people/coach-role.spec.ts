import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { Person } from '../../../gen/schulkern/core/v1/people';
import { StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { CoachRole } from './coach-role';
import { CoachSetting } from './coach-setting';
import { PeopleApi } from './people.api';

@Component({
  selector: 'sk-test-page',
  imports: [CoachRole, CoachSetting],
  template: `<sk-coach-role [person]="person()" [admin]="true" />
    <sk-coach-setting [required]="required()" [version]="version()" />`,
})
class TestPage {
  readonly person = signal(Person.fromPartial({ id: 'lukas', firstName: 'Lukas', coachRole: true, coachees: 9 }));
  readonly required = signal(false);
  readonly version = signal(1n);
}

// REQ-CUST-GOV-065; UJ-17.E128.
describe('who can be a coach', () => {
  async function render() {
    const calls: unknown[] = [];
    let refuse: Error | null = null;
    const done = (call: unknown[]) => {
      calls.push(call);
      return refuse ? Promise.reject(refuse) : Promise.resolve();
    };
    const changes = signal(0);
    TestBed.configureTestingModule({
      providers: [
        {
          provide: I18n,
          useValue: { t: (k: string, p?: object) => k.replace('people.', '') + (p ? JSON.stringify(p) : '') },
        },
        {
          provide: PeopleApi,
          useValue: {
            changes,
            setCoachRole: (...a: unknown[]) => done(a),
            saveCoachSettings: (...a: unknown[]) => done(a),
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
    return {
      at,
      click,
      calls,
      changes,
      page: fixture.componentInstance,
      fixture,
      refuse: (e: Error | null) => (refuse = e),
    };
  }

  it('names the children before the role goes, and asks nothing where nobody has any', async () => {
    const p = await render();
    await p.click('coachRole.change');
    expect(p.calls).toEqual([]);
    expect(p.at('coachRole.ask')!.textContent).toContain('coachRole.keeps{"n":9,"name":"Lukas"}');
    await p.click('coachRole.cancel');
    expect(p.at('coachRole.ask')).toBeNull();
    await p.click('coachRole.change');
    p.refuse(new Error('offline'));
    await p.click('coachRole.take');
    expect(p.at('coachRole.failed')).not.toBeNull();
    p.refuse(null);
    await p.click('coachRole.take');
    expect(p.calls.at(-1)).toEqual(['lukas', false]);
    expect(p.at('coachRole.ask')).toBeNull();
    expect(p.changes()).toBe(1);
    p.page.person.set(Person.fromPartial({ id: 'ruth', firstName: 'Ruth' }));
    await p.fixture.whenStable();
    await p.click('coachRole.change');
    expect(p.calls.at(-1)).toEqual(['ruth', true]);
  });

  it('saves the setting, and shows what holds when somebody else was first', async () => {
    const p = await render();
    expect(p.at('coachSetting.save')!.disabled).toBe(true);
    await p.click('coachSetting.role');
    p.refuse(new StepUpCancelled());
    await p.click('coachSetting.save');
    expect(p.at('coachSetting.failed')).toBeNull();
    p.refuse(new GrpcError(GrpcStatus.ABORTED, 'stale'));
    await p.click('coachSetting.save');
    expect(p.at('coachSetting.failed')!.textContent).toContain('coachSetting.stale');
    p.page.version.set(2n);
    await p.fixture.whenStable();
    expect(p.at('coachSetting.teachers')!.checked).toBe(true);
    await p.click('coachSetting.role');
    p.refuse(null);
    await p.click('coachSetting.save');
    expect(p.calls.at(-1)).toEqual([true, 2n]);
    expect(p.at('coachSetting.saved')!.textContent).toBe('coachSetting.saved');
  });
});
