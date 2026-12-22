import { ComponentFixture, TestBed } from '@angular/core/testing';
import { Component, inject, signal } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { of, throwError } from 'rxjs';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ListPlanTextsResponse, PlanText, SavePlanTextRequest } from '../../../../gen/schulkern/epochs/v1/plan_texts';
import { I18n } from '../../../core/i18n/i18n';
import { OwnText } from './own-text';
import { PlanOf, PlanTexts, textIn, weekLabel } from './plan-texts';
import { TextWeek } from './text-week';

const monday = (day: number) => ({ year: 2026, month: 11, day });

/** A page with the study time of a plan, as Meine Woche shows it. */
@Component({
  selector: 'sk-test-page',
  imports: [OwnText, TextWeek],
  template: `<sk-text-week /><sk-own-text enrolment="study" title="Lernzeit" [weekly]="weekly()" />
    <sk-own-text enrolment="wood" title="Werken" />`,
  providers: [PlanTexts],
})
class TestPage {
  static readonly of = signal<PlanOf | null>({ studentId: 'nora', epochId: 'e2' });
  readonly weekly = signal(true);
  constructor() {
    inject(PlanTexts).follow(
      () => TestPage.of(),
      () => undefined,
    );
  }
}

// REQ-CUST-ACAD-086 (UJ-02.S104, S105): the text of the week that is shown, and whom a save is for.
describe('the own text of a student', () => {
  const request = vi.fn();
  let field: PlanText;
  let canWrite: boolean;
  let fixture: ComponentFixture<TestPage>;

  beforeEach(() => {
    field = PlanText.fromPartial({
      enrolmentId: 'study',
      text: 'Geschichte 1',
      weeks: [{ week: monday(9), text: 'Vortrag üben' }],
    });
    canWrite = true;
    TestPage.of.set({ studentId: 'nora', epochId: 'e2' });
    request.mockReset();
    request.mockImplementation((_s: unknown, method: { name: string }) =>
      of(
        method.name === 'SavePlanText'
          ? { text: field }
          : ListPlanTextsResponse.fromPartial({
              texts: [field],
              weeks: [monday(2), monday(9)],
              week: monday(2),
              canWrite,
            }),
      ),
    );
    TestBed.configureTestingModule({
      imports: [TestPage],
      providers: [
        { provide: I18n, useValue: { t: (k: string) => k } },
        { provide: NG_GO_RPC_CLIENT, useValue: { createTransport: () => ({ request }) } },
      ],
    });
  });

  const settle = async () => {
    await fixture.whenStable();
    fixture.detectChanges();
    await fixture.whenStable();
  };
  const open = async () => {
    fixture = TestBed.createComponent(TestPage);
    await settle();
  };
  const all = (id: string) => [
    ...(fixture.nativeElement as HTMLElement).querySelectorAll<HTMLElement>(`[data-e2e="ownText.${id}"]`),
  ];
  const type = async (text: string) => {
    const input = all('input')[0] as HTMLInputElement;
    input.value = text;
    input.dispatchEvent(new Event('input'));
    await settle();
  };
  const saved = () => request.mock.calls.at(-1)![2] as SavePlanTextRequest;

  it('shows the text of the week that is chosen, and nothing for a module without a text field', async () => {
    await open();
    expect(all('text').map((e) => e.textContent)).toEqual(['Geschichte 1']);
    const week = all('week')[0] as HTMLSelectElement;
    expect([...week.options].map((o) => o.textContent)).toEqual(['02.11.–06.11.', '09.11.–13.11.']);
    week.value = '2026-11-09';
    week.dispatchEvent(new Event('change'));
    await settle();
    expect(all('text').map((e) => e.textContent)).toEqual(['Vortrag üben']);
    expect(textIn(field, '')).toBe('Geschichte 1');
    expect(weekLabel({ year: 2026, month: 12, day: 28 })).toBe('28.12.–01.01.');
  });

  it('saves for every week, or for the week that is shown', async () => {
    await open();
    all('edit')[0]!.click();
    await settle();
    await type('  Mathe  ');
    all('save')[0]!.click();
    await settle();
    expect(saved()).toMatchObject({
      studentId: 'nora',
      enrolmentId: 'study',
      text: 'Mathe',
      week: undefined,
      insteadOfWeek: undefined,
    });
    expect(all('form')).toHaveLength(0);
    all('edit')[0]!.click();
    await settle();
    all('single')[0]!.click();
    await type('Mathe');
    all('save')[0]!.click();
    await settle();
    expect(saved()).toMatchObject({ text: 'Mathe', week: monday(2) });
  });

  it('without the tick of a week with a text of its own, the text for every week takes its place', async () => {
    await open();
    const week = all('week')[0] as HTMLSelectElement;
    week.value = '2026-11-09';
    week.dispatchEvent(new Event('change'));
    await settle();
    all('edit')[0]!.click();
    await settle();
    expect((all('single')[0] as HTMLInputElement).checked).toBe(true);
    all('single')[0]!.click();
    await type('Mathe');
    all('save')[0]!.click();
    await settle();
    expect(saved()).toMatchObject({ text: 'Mathe', week: undefined, insteadOfWeek: monday(9) });
  });

  it('has no choice of the week where the page shows the epoch', async () => {
    fixture = TestBed.createComponent(TestPage);
    fixture.componentInstance.weekly.set(false);
    await settle();
    all('edit')[0]!.click();
    await settle();
    expect(all('single')).toHaveLength(0);
  });

  it('keeps what was typed when it was not saved', async () => {
    await open();
    all('edit')[0]!.click();
    await settle();
    await type('Mathe');
    request.mockImplementationOnce(() => throwError(() => new Error('offline')));
    all('save')[0]!.click();
    await settle();
    expect(all('failed')).toHaveLength(1);
    expect((all('input')[0] as HTMLInputElement).value).toBe('Mathe');
  });

  it('is to read only for whoever may not write', async () => {
    canWrite = false;
    await open();
    expect(all('text')).toHaveLength(1);
    expect(all('edit')).toHaveLength(0);
  });
});
