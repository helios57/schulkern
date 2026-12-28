import { TestBed } from '@angular/core/testing';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of, throwError } from 'rxjs';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { I18n } from '../../../core/i18n/i18n';
import { EnrolmentRules } from './enrolment-rules';

interface Rule {
  levelId: string;
  name: string;
  student: boolean;
  guardians: boolean;
  copyEnrolments: boolean;
}

// REQ-CUST-ACAD-085 (UJ-02.S101): each choice is saved at once and alone; one that was not saved goes back.
describe('who enrols, the setting', () => {
  let held: Rule;
  const request = vi.fn();
  let el: HTMLElement;
  let settle: () => Promise<void>;

  beforeEach(async () => {
    held = { levelId: 'o', name: 'Oberstufe', student: true, guardians: true, copyEnrolments: false };
    request.mockReset();
    request.mockImplementation((_s: unknown, method: { name: string }, req: Partial<Rule>) => {
      if (method.name === 'SaveEnrolmentRule')
        held = {
          ...held,
          student: req.student ?? held.student,
          guardians: req.guardians ?? held.guardians,
          copyEnrolments: req.copyEnrolments ?? held.copyEnrolments,
        };
      return of({ rules: [held] });
    });
    TestBed.configureTestingModule({
      imports: [EnrolmentRules],
      providers: [
        { provide: I18n, useValue: { t: (k: string) => k } },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
      ],
    });
    const fixture = TestBed.createComponent(EnrolmentRules);
    settle = async () => {
      await fixture.whenStable();
      fixture.detectChanges();
    };
    await settle();
    await settle();
    el = fixture.nativeElement as HTMLElement;
  });

  const who = () => el.querySelector<HTMLSelectElement>('[data-e2e="enrolRules.who"]')!;
  const parents = () => el.querySelector<HTMLInputElement>('[data-e2e="enrolRules.guardians"]')!;
  const sent = () => {
    const { levelId, student, guardians } = request.mock.calls.at(-1)![2] as Partial<Rule>;
    return { levelId, student, guardians };
  };

  it('sends only what was changed', async () => {
    who().value = 'coach';
    who().dispatchEvent(new Event('change'));
    await settle();
    expect(sent()).toEqual({ levelId: 'o', student: false, guardians: undefined });
    parents().click();
    await settle();
    expect(sent()).toEqual({ levelId: 'o', student: undefined, guardians: false });
    expect([who().value, parents().checked]).toEqual(['coach', false]);
    expect(el.querySelector('[data-e2e="enrolRules.status"]')!.textContent).toContain('saved');
  });

  // REQ-CUST-ACAD-104 (UJ-17.S216)
  it('says for a level whether a copy may take the enrolments along', async () => {
    const copy = () => el.querySelector<HTMLSelectElement>('[data-e2e="enrolRules.copy"]')!;
    copy().value = 'possible';
    copy().dispatchEvent(new Event('change'));
    await settle();
    expect(request.mock.calls.at(-1)![2]).toMatchObject({ levelId: 'o', copyEnrolments: true });
    request.mockImplementationOnce(() => throwError(() => new Error('offline')));
    copy().value = 'never';
    copy().dispatchEvent(new Event('change'));
    await settle();
    expect(copy().value).toBe('possible');
  });

  it('goes back to what holds when it was not saved', async () => {
    request.mockImplementationOnce(() => throwError(() => new Error('offline')));
    parents().click();
    await settle();
    expect(parents().checked).toBe(true);
    expect(el.querySelector('[data-e2e="enrolRules.failed"]')).not.toBeNull();
  });
});
