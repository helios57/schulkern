import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it } from 'vitest';
import { GetStudentFeedbackResponse, YearSummary } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { StudentFeedbackCard } from './student-feedback';

// *Rückmeldungen* and *Jahreszusammenfassungen* in a student's plan (slices 2F.12, 2F.13): read by every teacher, changed by the coach.

const summary = YearSummary.fromPartial({
  studentId: 's1',
  moduleId: 'm1',
  academicYearId: 'y1',
  title: 'Theater',
  text: 'viel Mut',
  writtenByName: 'Ruth Ammann',
  updatedByName: 'Ruth Ammann',
  informs: true,
  canEdit: true,
});

async function card(
  d: Partial<GetStudentFeedbackResponse> | (() => Partial<GetStudentFeedbackResponse>),
  save: (text: string, version: bigint) => Promise<YearSummary>,
) {
  const api = {
    changes: signal(0),
    studentFeedback: () => Promise.resolve(GetStudentFeedbackResponse.fromPartial(typeof d === 'function' ? d() : d)),
    follow: () => signal(0),
    saveSummary: (_: YearSummary, text: string, version: bigint) => save(text, version),
  };
  TestBed.overrideComponent(StudentFeedbackCard, { set: { providers: [{ provide: EvaluationApi, useValue: api }] } });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  const fixture = TestBed.createComponent(StudentFeedbackCard);
  for (const [k, v] of Object.entries({ studentId: 's1', epochId: 'e2', epochNumber: 2, firstName: 'Julia' }))
    fixture.componentRef.setInput(k, v);
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.detectChanges();
      await fixture.whenStable();
      for (let tick = 0; tick < 5; tick++) await Promise.resolve();
    }
    fixture.detectChanges();
  };
  await settle();
  const at = (id: string) => (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  return { at, settle };
}

const never = () => Promise.reject(new Error('not called'));

describe('the feedback of a student', () => {
  it('shows nothing for a student with completion sheets', async () => {
    const c = await card({}, never);
    expect(c.at('coach.feedback')).toBeNull();
    expect(c.at('coach.summaries')).toBeNull();
  });

  it('offers no change to a reader who may not make one', async () => {
    const c = await card({ summaries: [{ ...summary, canEdit: false }] }, never);
    expect(c.at('coach.summary.text')!.textContent).toContain('viel Mut');
    expect(c.at('coach.summary.edit')).toBeNull();
  });

  it('names who is told, refuses a text over the limit and shows who changed it', async () => {
    const c = await card({ summaries: [summary] }, (text) =>
      Promise.resolve({ ...summary, text, changed: true, updatedByName: 'Daniel Ryser' }),
    );
    c.at('coach.summary.edit')!.click();
    await c.settle();
    expect(c.at('coach.summary.tells')!.textContent).toContain('Ruth Ammann');
    const input = c.at('coach.summary.input') as HTMLTextAreaElement;
    const type = async (text: string) => {
      input.value = text;
      input.dispatchEvent(new Event('input'));
      await c.settle();
    };
    await type('a'.repeat(1001));
    expect((c.at('coach.summary.save') as HTMLButtonElement).disabled).toBe(true);
    await type('grossen Mut');
    c.at('coach.summary.save')!.click();
    await c.settle();
    expect(c.at('coach.summary.text')!.textContent).toContain('grossen Mut');
    expect(c.at('coach.summary.by')!.textContent).toContain('geändert von Daniel Ryser');
  });

  it('keeps the typed text when the teacher saved meanwhile, shows hers and replaces it with the next save', async () => {
    let held = { ...summary, rowVersion: 1n };
    const c = await card(
      () => ({ summaries: [held] }),
      (text, version) => {
        if (version !== held.rowVersion) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
        held = { ...held, text, rowVersion: version + 1n };
        return Promise.resolve(held);
      },
    );
    c.at('coach.summary.edit')!.click();
    await c.settle();
    const input = c.at('coach.summary.input') as HTMLTextAreaElement;
    input.value = 'grossen Mut';
    input.dispatchEvent(new Event('input'));
    held = { ...held, text: 'viel Mut und Humor', rowVersion: 2n };
    c.at('coach.summary.save')!.click();
    await c.settle();
    expect(held.text).toBe('viel Mut und Humor');
    expect(c.at('coach.summary.failed')!.textContent).toContain('Inzwischen hat jemand anders');
    expect(c.at('coach.summary.other')!.textContent).toBe('viel Mut und Humor');
    expect((c.at('coach.summary.input') as HTMLTextAreaElement).value).toBe('grossen Mut');
    c.at('coach.summary.save')!.click();
    await c.settle();
    expect(held).toMatchObject({ text: 'grossen Mut', rowVersion: 3n });
    expect(c.at('coach.summary.text')!.textContent).toBe('grossen Mut');
  });

  it('stays open with what was typed while the save ran', async () => {
    let held = { ...summary, rowVersion: 1n };
    let answer: () => void = () => undefined;
    const c = await card(
      () => ({ summaries: [held] }),
      async (text, version) => {
        held = { ...held, text, rowVersion: version + 1n };
        const saved = held;
        await new Promise<void>((r) => (answer = r));
        return saved;
      },
    );
    c.at('coach.summary.edit')!.click();
    await c.settle();
    const type = async (text: string) => {
      const input = c.at('coach.summary.input') as HTMLTextAreaElement;
      input.value = text;
      input.dispatchEvent(new Event('input'));
      await c.settle();
    };
    await type('grossen Mut');
    c.at('coach.summary.save')!.click();
    await type('grossen Mut und Humor');
    answer();
    await c.settle();
    expect((c.at('coach.summary.input') as HTMLTextAreaElement).value).toBe('grossen Mut und Humor');
    c.at('coach.summary.save')!.click();
    await c.settle();
    answer();
    await c.settle();
    expect(held).toMatchObject({ text: 'grossen Mut und Humor', rowVersion: 3n });
    expect(c.at('coach.summary.input')).toBeNull();
  });
});
