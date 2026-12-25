import { GetWeekPlanStartResponse, WeekPlan } from '../../../gen/schulkern/weekplans/v1/weekplans';
import {
  PlanDraft,
  areasOf,
  draftOf,
  fromPrevious,
  fromTemplate,
  newArea,
  newStep,
  newTask,
  saysOf,
  taskDraft,
  up,
  withTask,
  wrongIn,
} from './draft';

const plan = WeekPlan.fromPartial({
  id: 'p',
  firstDay: { year: 2027, month: 1, day: 5 },
  lastDay: { year: 2027, month: 1, day: 12 },
  areas: [
    {
      id: 'l',
      name: 'Lesen',
      tasks: [
        { id: 'a', text: 'Buch', done: true, important: true, steps: [{ id: 's', text: 'Seite 31', done: true }] },
        { id: 'o', text: 'Referat', own: true, done: true },
      ],
    },
    { id: 'r', name: 'Rechnen', tasks: [{ id: 'b', text: 'Einmaleins', goal: 'Ich kann es', steps: [] }] },
  ],
});
const start = GetWeekPlanStartResponse.fromPartial({
  areas: ['Lesen', 'Schreiben'],
  previous: plan,
  firstDay: { year: 2027, month: 1, day: 12 },
  lastDay: { year: 2027, month: 1, day: 19 },
});
const texts = (d: PlanDraft) => d.areas.map((a) => `${a.name}: ${a.tasks.map((t) => t.text).join(', ')}`);

// The form of a week plan (issue 518; UJ-16.S102, E102).
describe('the draft of a week plan', () => {
  it('keeps the ids of a stored plan and leaves the tasks of the child out', () => {
    const d = draftOf(plan, ['x']);
    expect([d.first, d.last, d.leftOut]).toEqual(['05.01.2027', '12.01.2027', ['x']]);
    expect(texts(d)).toEqual(['Lesen: Buch', 'Rechnen: Einmaleins']);
    expect(areasOf(d)[0]!.tasks[0]).toMatchObject({ id: 'a', important: true, steps: [{ id: 's', done: false }] });
  });

  it('begins with the template, or like the last plan with what was done, without its ticks', () => {
    expect(texts(fromTemplate(start))).toEqual(['Lesen: ', 'Schreiben: ']);
    const d = fromPrevious(start);
    expect([d.first, d.last]).toEqual(['12.01.2027', '19.01.2027']);
    expect(texts(d)).toEqual(['Lesen: Buch', 'Rechnen: ']);
    expect(areasOf(d)[0]).toMatchObject({
      id: '',
      tasks: [{ id: '', takenFrom: '', steps: [{ id: '', done: false }] }],
    });
  });

  it('takes an open task over into its area, with its finished steps', () => {
    const taken = taskDraft({ ...plan.areas[0]!.tasks[0]!, done: false }, 'taken');
    expect(areasOf(withTask(fromTemplate(start), 'lesen', taken))[0]!.tasks[0]).toMatchObject({
      id: '',
      takenFrom: 'a',
      steps: [{ id: '', text: 'Seite 31', done: true }],
    });
    expect(texts(withTask(fromTemplate(start), 'Rechnen', taken))).toEqual(['Lesen: ', 'Schreiben: ', 'Rechnen: Buch']);
    expect(texts(withTask(fromTemplate(start), '', newTask('Ziel')))).toEqual(['Lesen: Ziel', 'Schreiben: ']);
  });

  it('says what is wrong, and drops lines that say nothing', () => {
    const good = fromTemplate(start);
    expect(wrongIn(good)).toBeUndefined();
    expect(wrongIn({ ...good, last: '1.2' })?.days).toBe('weekplans.error.day');
    expect(wrongIn({ ...good, last: '11.01.2027' })?.days).toBe('weekplans.error.order');
    expect(wrongIn({ ...good, last: '13.02.2027' })?.days).toBe('weekplans.error.long');
    expect(wrongIn({ ...good, areas: [] })?.areas).toBe('weekplans.error.noArea');
    const at = (area: ReturnType<typeof newArea>) => {
      const wrong = wrongIn({ ...good, areas: [newArea('Lesen'), area] });
      return [...(wrong?.at.values() ?? [])];
    };
    expect(at(newArea(' '))).toEqual(['weekplans.error.areaName']);
    expect(at(newArea('lesen '))).toEqual(['weekplans.error.areaTwice']);
    expect(at(newArea('A', [newTask()]))).toEqual([]);
    expect(at(newArea('A', [{ ...newTask(), steps: [newStep('x')] }]))).toEqual(['weekplans.error.text']);
    for (const link of ['javascript:alert(1)', 'lernen.example.ch', 'https://a:b@example.ch'])
      expect(at(newArea('A', [{ ...newTask('x'), link }]))).toEqual(['weekplans.error.link']);
    expect(at(newArea('A', [{ ...newTask('x'), link: 'https://lernen.example.ch/6?a=1' }]))).toEqual([]);
    const blank = {
      ...good,
      areas: [newArea('A', [newTask(), { ...newTask('x'), steps: [newStep(), newStep('y')] }])],
    };
    expect(areasOf(blank)[0]!.tasks.map((t) => [t.text, t.steps.map((s) => s.text)])).toEqual([['x', ['y']]]);
    expect(saysOf(blank)).not.toBe(saysOf(good));
  });

  it('moves an item one place up', () => {
    expect(up(['a', 'b', 'c'], 2)).toEqual(['a', 'c', 'b']);
    expect(up(['a', 'b'], 0)).toEqual(['a', 'b']);
  });
});
