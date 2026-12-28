import { GrpcError, GrpcStatus } from 'nggorpc';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { CompletionProgress } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { CompletionProgressCard } from './completion-progress';

// The card *Abschlüsse Epoche 2* of a coachee (slice 2F.10): when it shows, what it says and what a click does.

const base = CompletionProgress.fromPartial({
  studentId: 's1',
  epochId: 'e2',
  epochNumber: 2,
  modules: 3,
  open: 0,
  due: true,
  nextEpochNumber: 3,
  nextEpochFirstDay: { year: 2027, month: 1, day: 4 },
  guardianNames: ['Mirjam Keller'],
});

async function card(first: CompletionProgress, notify: () => Promise<CompletionProgress>) {
  let current = first;
  const api = {
    changes: signal(0),
    progress: () => Promise.resolve(current),
    notifyParents: () => notify().then((p) => (current = p)),
  };
  TestBed.overrideComponent(CompletionProgressCard, {
    set: { providers: [{ provide: EvaluationApi, useValue: api }] },
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  const fixture = TestBed.createComponent(CompletionProgressCard);
  fixture.componentRef.setInput('studentId', 's1');
  fixture.componentRef.setInput('epochId', 'e2');
  fixture.componentRef.setInput('firstName', 'Nora');
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  await settle();
  const at = (id: string) =>
    (fixture.nativeElement as HTMLElement).querySelector<HTMLButtonElement>(`[data-e2e="${id}"]`);
  const text = (id: string) => at(id)?.textContent?.trim();
  return { at, text, settle };
}

const never = () => Promise.reject(new Error('not called'));

describe('the completions of a coachee’s epoch', () => {
  it('shows nothing before the closing week', async () => {
    const c = await card({ ...base, open: 3, due: false }, never);
    expect(c.at('coach.done')).toBeNull();
  });

  it('offers no click while something is open and says when the parents get the notice', async () => {
    const c = await card({ ...base, open: 1 }, never);
    expect(c.text('coach.done.line')).toBe('Noch 1 Abschluss offen.');
    expect(c.at('coach.done.notify')!.disabled).toBe(true);
    expect(c.text('coach.done.why')).toContain('04.01.2027');
  });

  it('names the parents it tells, tells them once and says by whom', async () => {
    const told = { ...base, parentsNotifiedOn: { year: 2026, month: 12, day: 18 }, parentsNotifiedBy: 'Lukas Meier' };
    const c = await card(base, () => Promise.resolve(told));
    expect(c.text('coach.done.tells')).toContain('Mirjam Keller');
    c.at('coach.done.notify')!.click();
    await c.settle();
    expect(c.text('coach.done.line')).toBe('Eltern benachrichtigt am 18.12.2026 von Lukas Meier');
    expect(c.at('coach.done.notify')).toBeNull();
    expect(c.text('coach.done.status')).toContain('benachrichtigt');
  });

  it('says so when the parents were not told, and when the server told them', async () => {
    const c = await card(base, () => Promise.reject(new Error('offline')));
    c.at('coach.done.notify')!.click();
    await c.settle();
    expect(c.text('coach.done.failed')).toContain('noch einmal versuchen');
    TestBed.resetTestingModule();
    const copied = await card(base, () =>
      Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'plan_not_confirmed')),
    );
    copied.at('coach.done.notify')!.click();
    await copied.settle();
    expect(copied.text('coach.done.failed')).toContain('Bestätige zuerst den Plan.');
    TestBed.resetTestingModule();
    const auto = await card({ ...base, open: 1, parentsNotifiedOn: { year: 2027, month: 1, day: 4 } }, never);
    expect(auto.text('coach.done.line')).toBe('Eltern benachrichtigt am 04.01.2027 (automatisch)');
  });
});
