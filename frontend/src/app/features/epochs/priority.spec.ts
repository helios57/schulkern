import { TestBed } from '@angular/core/testing';
import { PlacePriority, PriorityRule } from '../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../core/i18n/i18n';
import { PriorityChoice, complete, priorityText } from './priority';
import { planDictionary } from './plan/plan.i18n';

describe('the choice of grades with priority', () => {
  const none = (): PlacePriority => ({ rule: PriorityRule.PRIORITY_RULE_NONE, grades: [] });

  async function render() {
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('plan', planDictionary);
    const fixture = TestBed.createComponent(PriorityChoice);
    fixture.componentRef.setInput('fieldId', 'x');
    fixture.componentRef.setInput('priority', none());
    fixture.componentRef.setInput('rules', [PriorityRule.PRIORITY_RULE_NONE, PriorityRule.PRIORITY_RULE_GRADES]);
    const picked: PlacePriority[] = [];
    fixture.componentInstance.picked.subscribe((p) => picked.push(p));
    fixture.detectChanges();
    const host = fixture.nativeElement as HTMLElement;
    const pick = (rule: PriorityRule) => {
      const select = host.querySelector('select')!;
      select.value = String(rule);
      select.dispatchEvent(new Event('change'));
      fixture.detectChanges();
    };
    const grade = (g: number) => host.querySelector<HTMLInputElement>(`[data-e2e="priority.grade.${g}"]`);
    return { i18n, fixture, host, pick, picked, grade };
  }

  it('tells the page the chosen grades in their order, and an unfinished choice that cannot be saved', async () => {
    const t = await render();
    t.pick(PriorityRule.PRIORITY_RULE_GRADES);
    expect(t.picked.map(complete)).toEqual([false]);
    expect(t.host.querySelector('[data-e2e="priority.missing"]')).not.toBeNull();
    t.grade(11)!.click();
    t.grade(10)!.click();
    t.fixture.detectChanges();
    expect(t.picked.map((p) => p.grades)).toEqual([[], [11], [10, 11]]);
    expect(t.host.querySelector('[data-e2e="priority.missing"]')).toBeNull();
    // The last one unticked: the page is told, so it does not save the grades of before.
    t.grade(11)!.click();
    t.grade(10)!.click();
    t.fixture.detectChanges();
    expect(t.picked.map(complete)).toEqual([false, true, true, true, false]);
    expect(t.host.querySelector('[data-e2e="priority.missing"]')).not.toBeNull();
  });

  it('keeps an unfinished choice when the same rule is read again, and gives way to another one', async () => {
    const t = await render();
    t.pick(PriorityRule.PRIORITY_RULE_GRADES);
    t.fixture.componentRef.setInput('priority', none());
    t.fixture.detectChanges();
    expect(t.grade(11)).not.toBeNull();
    t.fixture.componentRef.setInput('priority', { rule: PriorityRule.PRIORITY_RULE_GRADES, grades: [9] });
    t.fixture.detectChanges();
    expect(t.grade(9)!.checked).toBe(true);
  });

  it('names the grades of an offering, and nothing without any', async () => {
    const { i18n } = await render();
    expect(priorityText(i18n, [])).toBe('');
    expect(priorityText(i18n, [11])).toMatch(/^Vortritt: ./);
  });
});
