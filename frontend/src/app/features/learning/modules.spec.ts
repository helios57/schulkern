import { Component, WritableSignal, input, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  SaveYearReportFieldRequest,
  YearReport,
  YearReportFeedbackMark,
  YearReportFieldPart,
  YearReportFieldState,
} from '../../../gen/schulkern/learning/v1/year_report';
import {
  YearReportBegin,
  YearReportBlock,
  YearReportBlockKind,
  YearReportModules,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { BlockPanel } from './block-panel';
import { ExtraField } from './extra-field';
import { Held } from './held';
import { fieldName } from './labels';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { Leaving } from './leave';
import { ModuleSettings } from './module-settings';
import { ReportField } from './report-field';
import { SentenceList } from './sentence-list';
import { SuggestionList } from './suggestion-list';
import { YearReportTemplatePage } from './template.page';

// The fields that come from modules (slice 6B.4; REQ-CUST-ACAD-072; UJ-02.S84-S86, E18, E81) and the running text (slice 6B.5): a draft is confirmed as it stands and never when it is
// too long, a suggestion is taken with one click, and a choice the server refused goes back.

let last: ComponentFixture<unknown> | undefined;

async function render<T>(component: new () => T, api: object, inputs: () => Record<string, unknown>) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      Leaving,
      { provide: LearningApi, useValue: { connects: signal(0), connected: signal(true), ...api } },
      { provide: SessionStore, useValue: { me: signal({ userId: 'daniel' }) } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('learning', learningDictionary);
  const fixture = TestBed.createComponent(component);
  last = fixture;
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      for (const [k, v] of Object.entries(inputs())) fixture.componentRef.setInput(k, v);
      fixture.detectChanges();
      for (let i = 0; i < 20; i++) await Promise.resolve();
    }
  };
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  document.body.append(el);
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  return { i18n, settle, all, at: <E extends HTMLElement>(id: string) => el.querySelector<E>(`[data-e2e="${id}"]`) };
}

type Fields = Parameters<typeof YearReport.fromPartial>[0]['sections'];

async function field(f: NonNullable<NonNullable<Fields>[number]['fields']>[number]) {
  const changes: SaveYearReportFieldRequest['change'][] = [];
  const report = () =>
    YearReport.fromPartial({
      studentId: 'julia',
      academicYearId: 'y1',
      language: 'de-CH',
      sections: [{ fields: [f] }],
    });
  const held = new Held<YearReport>(() => Promise.resolve(report()));
  await held.reload();
  const api = {
    saveField: (r: SaveYearReportFieldRequest) => {
      changes.push(r.change);
      return Promise.resolve({ version: 1n, at: undefined });
    },
  };
  const page = await render(ReportField, api, () => ({
    held,
    report: held.value(),
    field: held.value()!.sections[0]!.fields[0]!,
    personLink: '',
  }));
  return { ...page, changes, name: () => fieldName(page.i18n, held.value()!.sections[0]!.fields[0]!) };
}

afterEach(() => TestBed.resetTestingModule());

describe('a field of modules', () => {
  const draft = {
    key: { blockId: 'b1', itemId: 'm1', part: YearReportFieldPart.YEAR_REPORT_FIELD_PART_PERSONAL },
    kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_OFFERINGS,
    name: 'Theater',
    state: YearReportFieldState.YEAR_REPORT_FIELD_STATE_DRAFT,
    spans: [{ text: 'Sie spielte mutig.' }],
    maxLength: 30,
  };

  it('confirms the draft of an offering as it stands', async () => {
    const page = await field(draft);
    expect(page.name()).toBe('Theater: Persönliche Sätze');
    expect(page.at('yr.field.state')!.textContent).toContain('Entwurf prüfen');
    page.at('yr.field.confirm')!.click();
    await page.settle();
    expect(page.changes).toEqual([{ $case: 'text', text: 'Sie spielte mutig.' }]);
  });

  it('shows the draft that is made anew and confirms no text she has not seen', async () => {
    let shown = 'Alter Entwurf.';
    const report = () =>
      YearReport.fromPartial({
        studentId: 'julia',
        academicYearId: 'y1',
        sections: [{ fields: [{ ...draft, spans: [{ text: shown }] }] }],
      });
    const held = new Held<YearReport>(() => Promise.resolve(report()));
    await held.reload();
    const changes: unknown[] = [];
    const api = {
      saveField: (r: SaveYearReportFieldRequest) => {
        changes.push(r.change);
        return Promise.resolve({ version: 1n, at: undefined });
      },
    };
    const page = await render(ReportField, api, () => ({
      held,
      report: held.value(),
      field: held.value()!.sections[0]!.fields[0]!,
      personLink: '',
    }));
    const box = page.at<HTMLTextAreaElement>('yr.field.text')!;
    box.focus();
    box.dispatchEvent(new Event('focus'));
    await page.settle();
    shown = 'Neuer Entwurf.';
    await held.reload();
    await page.settle();
    expect(box.value).toBe('Alter Entwurf.');
    // Pressing the button leaves the box, and the new draft comes in: it is shown, not saved.
    const confirm = page.at('yr.field.confirm')!;
    confirm.dispatchEvent(new Event('pointerdown'));
    box.dispatchEvent(new Event('blur'));
    await page.settle();
    confirm.click();
    await page.settle();
    expect(box.value).toBe('Neuer Entwurf.');
    expect(changes).toEqual([]);
    confirm.click();
    await page.settle();
    expect(changes).toEqual([{ $case: 'text', text: 'Neuer Entwurf.' }]);
  });

  it('shows a draft that is too long whole and does not confirm it', async () => {
    const page = await field({ ...draft, spans: [{ text: 'a'.repeat(31) }] });
    expect(page.at('yr.field.tooLong')!.textContent).toContain('Zu lang: 31 von 30 Zeichen');
    expect(page.at<HTMLButtonElement>('yr.field.confirm')!.disabled).toBe(true);
    expect(page.at<HTMLTextAreaElement>('yr.field.text')!.value.length).toBe(31);
  });

  it('takes the suggested sentence of a list, and the new opening sentence', async () => {
    const list = await field({
      key: { blockId: 'b2' },
      kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE,
      state: YearReportFieldState.YEAR_REPORT_FIELD_STATE_OPEN,
      suggestion: { text: 'Julia besuchte …', sentenceId: 's3', because: 'Fotografie' },
    });
    expect(list.at('yr.field.suggestion')!.textContent).toContain('«Fotografie»');
    list.at('yr.field.take')!.click();
    await list.settle();
    expect(list.changes).toEqual([{ $case: 'sentenceId', sentenceId: 's3' }]);

    TestBed.resetTestingModule();
    const opening = await field({
      key: { blockId: 'b1', part: YearReportFieldPart.YEAR_REPORT_FIELD_PART_OPENING },
      kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES,
      state: YearReportFieldState.YEAR_REPORT_FIELD_STATE_WRITTEN,
      adapted: true,
      spans: [{ text: 'Sie rechnete.' }],
      suggestion: { text: 'Julia war in diesen Modulen …' },
    });
    opening.at('yr.field.take')!.click();
    await opening.settle();
    expect(opening.changes).toEqual([{ $case: 'reset', reset: true }]);
  });
});

describe('the settings of a block of modules', () => {
  it('saves another subject with the sentences as they are, and goes back when it is refused', async () => {
    let refuse = '';
    let lost: Promise<never> | undefined;
    const saved: unknown[] = [];
    const template = YearReportTemplate.fromPartial({
      templateId: 't1',
      modulesOn: true,
      subjects: [
        { id: 'deu', name: 'Deutsch' },
        { id: 'mat', name: 'Mathematik' },
      ],
      sections: [
        {
          blocks: [
            {
              blockId: 'b1',
              kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_MODULES,
              moduleSettings: {
                modules: YearReportModules.YEAR_REPORT_MODULES_SUBJECT,
                subjectId: 'deu',
                openingOne: 'Eins.',
                openingMany: 'Viele.',
              },
            },
          ],
        },
      ],
    });
    const held = new Held<YearReportTemplate>(() => Promise.resolve(template));
    await held.reload();
    const api = {
      saveBlock: (r: { moduleSettings: unknown }) => {
        if (lost) return lost;
        if (refuse)
          return Promise.reject(
            new GrpcError(refuse === 'stale' ? GrpcStatus.ABORTED : GrpcStatus.FAILED_PRECONDITION, refuse),
          );
        saved.push(r.moduleSettings);
        return Promise.resolve({ version: 1n, at: undefined, blockId: 'b1' });
      },
    };
    const page = await render(ModuleSettings, api, () => ({
      held,
      template: held.value(),
      block: held.value()!.sections[0]!.blocks[0]!,
    }));
    const which = page.at<HTMLSelectElement>('yr.modules.which')!;
    const pick = async (id: string) => {
      which.value = id;
      which.dispatchEvent(new Event('change'));
      await page.settle();
    };
    await pick('mat');
    expect(saved).toEqual([
      {
        modules: YearReportModules.YEAR_REPORT_MODULES_SUBJECT,
        subjectId: 'mat',
        openingOne: 'Eins.',
        openingMany: 'Viele.',
      },
    ]);
    refuse = 'stale';
    await pick('other-level');
    expect(which.value).toBe('deu');
    expect(page.at('yr.modules.error')).not.toBeNull();
    // Two at once, the first one is refused: nothing is said beside the one that was saved.
    let lose!: (error: Error) => void;
    lost = new Promise((_, reject) => (lose = reject));
    for (const id of ['mat', 'deu']) {
      which.value = id;
      which.dispatchEvent(new Event('change'));
    }
    await page.settle();
    refuse = '';
    lose(new Error('lost'));
    lost = undefined;
    await page.settle();
    expect(saved).toHaveLength(2);
    expect(page.at('yr.modules.error')).toBeNull();
    refuse = 'has_text:2';
    await pick('mat');
    expect(which.value).toBe('deu');
    expect(page.at('yr.modules.error')!.textContent).toContain('diesen Baustein entfernen und einen neuen hinzufügen');
  });
});

// The running text (slice 6B.5; REQ-CUST-ACAD-076; UJ-02.S96, S18, E94).
describe('a running text', () => {
  const none = YearReportFeedbackMark.YEAR_REPORT_FEEDBACK_MARK_UNSPECIFIED;
  const workedIn = YearReportFeedbackMark.YEAR_REPORT_FEEDBACK_MARK_WORKED_IN;

  it('takes a suggestion in at the cursor with a space around it, and ticks a feedback only by the click', async () => {
    const report = YearReport.fromPartial({
      studentId: 'ben',
      academicYearId: 'y1',
      sections: [
        {
          fields: [
            {
              key: { blockId: 'b1' },
              kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT,
              name: 'Fliesstext',
              maxLength: 6000,
              spans: [{ text: 'Ben wuchs. Er sang.' }],
              offered: [{ suggestionId: 's1', title: 'Garten', text: 'Ben goss.' }],
              feedback: [
                { moduleId: 'm1', title: 'Waldmorgen', teachers: ['Ruth Ammann'], personal: 'Er kletterte.' },
                { moduleId: 'm2', title: 'Singkreis', mark: workedIn, changed: true },
              ],
            },
          ],
        },
      ],
    });
    const held = new Held<YearReport>(() => Promise.resolve(report));
    await held.reload();
    const marks: unknown[] = [];
    const api = {
      markFeedback: (...x: unknown[]) => {
        marks.push(x);
        return Promise.resolve();
      },
      saveField: () => Promise.resolve({ version: 1n, at: undefined }),
    };
    const page = await render(ReportField, api, () => ({
      held,
      report: held.value(),
      field: held.value()!.sections[0]!.fields[0]!,
      personLink: '',
    }));
    const box = page.at<HTMLTextAreaElement>('yr.field.text')!;
    box.setSelectionRange(10, 10);
    page.at('yr.text.insert')!.click();
    await page.settle();
    expect(box.value).toBe('Ben wuchs. Ben goss. Er sang.');
    expect(page.at('yr.feedback.count')!.textContent).toBe('1 von 2 eingebaut');
    page.at('yr.feedback.workedIn')!.click();
    await page.settle();
    const second = page.all('yr.feedback.workedIn')[1]!;
    second.click();
    await page.settle();
    // The one that changed since is ticked anew, not taken back.
    expect(marks).toEqual([
      ['ben', 'y1', 'm1', workedIn],
      ['ben', 'y1', 'm2', workedIn],
    ]);
    expect(none).toBe(0);
  });

  it('puts a feedback in at the cursor and marks it, and leaves the mark of one that is worked in already', async () => {
    const field = {
      key: { blockId: 'b1' },
      kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT,
      name: 'Fliesstext',
      maxLength: 6000,
      spans: [{ text: 'Ben wuchs.' }],
      feedback: [
        { moduleId: 'm1', title: 'Waldmorgen', general: 'Im Wald.', personal: 'Er kletterte.' },
        { moduleId: 'm2', title: 'Singkreis', personal: 'Er sang.', mark: workedIn },
        { moduleId: 'm3', title: 'Werken' },
      ],
    };
    const report = YearReport.fromPartial({
      studentId: 'ben',
      academicYearId: 'y1',
      sections: [{ fields: [field] }],
    });
    const held = new Held<YearReport>(() => Promise.resolve(report));
    await held.reload();
    const marks: unknown[] = [];
    const api = {
      markFeedback: (...x: unknown[]) => Promise.resolve(void marks.push(x)),
      saveField: () => Promise.resolve({ version: 1n, at: undefined }),
    };
    const page = await render(ReportField, api, () => ({
      held,
      report: held.value(),
      field: held.value()!.sections[0]!.fields[0]!,
      personLink: '',
    }));
    const box = page.at<HTMLTextAreaElement>('yr.field.text')!;
    box.setSelectionRange(10, 10);
    expect(page.all('yr.feedback.insert')).toHaveLength(2);
    page.all('yr.feedback.insert')[0]!.click();
    await page.settle();
    expect(box.value).toBe('Ben wuchs. Im Wald.\nEr kletterte.');
    page.all('yr.feedback.insert')[1]!.click();
    await page.settle();
    expect(box.value).toContain('Er sang.');
    expect(marks).toEqual([['ben', 'y1', 'm1', workedIn]]);
  });

  it('marks a feedback only once the text with it is saved: not when it is too long or somebody else was faster', async () => {
    const field = {
      key: { blockId: 'b1' },
      kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_RUNNING_TEXT,
      name: 'Fliesstext',
      maxLength: 20,
      spans: [{ text: 'Ben wuchs.' }],
      feedback: [
        { moduleId: 'm1', title: 'Waldmorgen', personal: 'Er kletterte auf jeden Baum.' },
        { moduleId: 'm2', title: 'Singkreis', personal: 'Er sang.' },
      ],
    };
    const now = { text: 'Ben wuchs.', version: 0n };
    const read = () =>
      YearReport.fromPartial({
        studentId: 'ben',
        academicYearId: 'y1',
        sections: [{ fields: [{ ...field, spans: [{ text: now.text }], rowVersion: now.version }] }],
      });
    const held = new Held<YearReport>(() => Promise.resolve(read()));
    await held.reload();
    const log: string[] = [];
    let answer: () => void = () => undefined;
    const api = {
      markFeedback: (...x: unknown[]) => Promise.resolve(void log.push(`mark ${x[2]}`)),
      saveField: async (r: { rowVersion: bigint; change: { text: string } }) => {
        await new Promise<void>((resolve) => (answer = resolve));
        if (r.rowVersion !== now.version) throw new GrpcError(GrpcStatus.ABORTED, 'stale');
        Object.assign(now, { text: r.change.text, version: now.version + 1n });
        log.push('saved');
        return { version: now.version, at: undefined };
      },
    };
    const page = await render(ReportField, api, () => ({
      held,
      report: held.value(),
      field: held.value()!.sections[0]!.fields[0]!,
      personLink: '',
    }));
    const box = page.at<HTMLTextAreaElement>('yr.field.text')!;
    const type = async (text: string) => {
      box.value = text;
      box.dispatchEvent(new Event('input'));
      await page.settle();
    };
    const insert = async (i: number) => {
      page.all('yr.feedback.insert')[i]!.click();
      await page.settle();
      answer();
      await page.settle();
    };
    await insert(0);
    expect(page.at('yr.field.text.error')).not.toBeNull();
    expect(log).toEqual([]);
    // Another person saved meanwhile: hers stands on the server, without the feedback.
    await type('Ben wuchs.');
    Object.assign(now, { text: 'Von Petra.', version: 1n });
    await insert(1);
    expect(page.at('yr.field.text.conflict')).not.toBeNull();
    expect(log).toEqual([]);
    page.at('yr.field.text.take')!.click();
    await page.settle();
    // Saved first, marked then.
    page.all('yr.feedback.insert')[1]!.click();
    await page.settle();
    expect(log).toEqual([]);
    answer();
    await page.settle();
    expect(log).toEqual(['saved', 'mark m2']);
  });

  it('keeps what was typed into a suggestion when somebody else was faster, and says what is wrong with a text', async () => {
    const template = YearReportTemplate.fromPartial({
      templateId: 't1',
      yearName: '2026/27',
      sites: [{ id: 'a', name: 'Lernwil' }],
      suggestions: [
        { suggestionId: 's1', title: 'Garten', text: '{Vorname} goss.', example: 'Mia goss.', rowVersion: 3n },
      ],
    });
    const held = new Held<YearReportTemplate>(() => Promise.resolve(template));
    await held.reload();
    let refusal = new GrpcError(GrpcStatus.ABORTED, 'stale');
    const sent: { rowVersion: bigint; text: string }[] = [];
    const api = {
      saveSuggestion: (r: { rowVersion: bigint; text: string }) => {
        sent.push(r);
        return Promise.reject(refusal);
      },
    };
    const page = await render(SuggestionList, api, () => ({ held, template: held.value() }));
    page.at('yr.suggestion.open')!.click();
    await page.settle();
    const text = page.at<HTMLTextAreaElement>('yr.suggestion.text')!;
    text.value = '{Vornahme} goss.';
    text.dispatchEvent(new Event('input'));
    page.at('yr.suggestion.save')!.click();
    await page.settle();
    expect(sent[0]).toMatchObject({ rowVersion: 3n, text: '{Vornahme} goss.' });
    expect(page.at('yr.suggestions.error')!.textContent).toContain('Nicht gespeichert');
    expect(page.at<HTMLTextAreaElement>('yr.suggestion.text')!.value).toBe('{Vornahme} goss.');
    refusal = new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'text:unknown:{Vornahme}:{Vorname}');
    page.at('yr.suggestion.save')!.click();
    await page.settle();
    expect(page.at('yr.suggestions.error')!.textContent).toContain('Meinst du {Vorname}?');
  });
});

// A field of one child (slice 6B.6; REQ-CUST-ACAD-077; UJ-02.S97).
// Whoever saves and closes at once waits for the answer (UJ-02.S86): the question "Nicht gespeichert" stands only when it was refused.
describe('an editor that is closed while its save runs', () => {
  /** A template whose saves are answered by hand. */
  async function slow() {
    const s = {
      otherLevel: false,
      title: 'Garten',
      version: 1n,
      answers: [] as ((ok: boolean) => void)[],
      sent: [] as { title: string; rowVersion: bigint }[],
      sentences: [] as string[],
    };
    const read = () =>
      YearReportTemplate.fromPartial({
        templateId: 't1',
        modulesOn: true,
        sections: [
          {
            blocks: [
              {
                blockId: 'b1',
                sentences: [
                  { sentenceId: 's1', text: 'plante.', rowVersion: s.version, suggestOtherLevel: s.otherLevel },
                ],
              },
            ],
          },
        ],
        suggestions: [{ suggestionId: 'g1', title: s.title, text: 'Mia goss.', rowVersion: s.version }],
      });
    const answer = (change: () => void) =>
      new Promise<object>((resolve, reject) =>
        s.answers.push((ok) => {
          if (!ok) return reject(new GrpcError(GrpcStatus.UNAVAILABLE, 'down'));
          change();
          s.version++;
          resolve({ version: s.version, at: undefined });
        }),
      );
    const held = new Held<YearReportTemplate>(() => Promise.resolve(read()));
    await held.reload();
    const api = {
      check: (_block: string, text: string) => {
        const lines = text.split('\n').filter(Boolean);
        return Promise.resolve({ lines: lines.map((x) => ({ text: x, problem: '', known: false })), tooMany: false });
      },
      addSentences: (_block: string, text: string) => {
        s.sentences.push(text);
        return answer(() => undefined);
      },
      saveSentence: (id: string, text: string, _version: bigint, when: { otherLevel: boolean }) => {
        s.sentences.push(`${id} ${text}`);
        return answer(() => (s.otherLevel = when.otherLevel));
      },
      saveSuggestion: (r: { title: string; rowVersion: bigint }) => {
        s.sent.push(r);
        return answer(() => (s.title = r.title));
      },
    };
    return { s, held, api };
  }

  async function sentence() {
    const { s, held, api } = await slow();
    const page = await render(SentenceList, api, () => ({
      held,
      template: held.value(),
      block: held.value()!.sections[0]!.blocks[0]!,
    }));
    page.at('yr.sentence.open')!.click();
    await page.settle();
    page.at('yr.sentence.otherLevel')!.click();
    await page.settle();
    return { ...page, s, leaving: TestBed.inject(Leaving) };
  }

  it('closes a sentence with its new conditions and asks nothing', async () => {
    const page = await sentence();
    page.at('yr.sentence.save')!.click();
    page.at('yr.sentence.close')!.click();
    await page.settle();
    expect(page.leaving.asking()).toBeUndefined();
    expect(page.at('yr.sentence.close')).not.toBeNull();
    page.s.answers[0]!(true);
    await page.settle();
    expect(page.leaving.asking()).toBeUndefined();
    expect(page.at('yr.sentence.when')!.textContent).toContain('Modul einer anderen Stufe');
  });

  it('closes a sentence whose text and conditions are one save', async () => {
    const page = await sentence();
    const box = page.at<HTMLTextAreaElement>('yr.sentence.edit')!;
    box.value = 'plante gut.';
    box.dispatchEvent(new Event('input'));
    page.at('yr.sentence.save')!.click();
    page.at('yr.sentence.close')!.click();
    await page.settle();
    expect(page.leaving.asking()).toBeUndefined();
    page.s.answers[0]!(true);
    await page.settle();
    expect(page.leaving.asking()).toBeUndefined();
    expect(page.s.answers).toHaveLength(1);
    expect(page.at('yr.sentence.when')).not.toBeNull();
  });

  it('asks when the save was refused, and at once when nothing was saved', async () => {
    const page = await sentence();
    page.at('yr.sentence.save')!.click();
    page.at('yr.sentence.close')!.click();
    await page.settle();
    page.s.answers[0]!(false);
    await page.settle();
    expect(page.at('yr.sentences.error')).not.toBeNull();
    page.leaving.asking()!(false);
    await page.settle();
    expect(page.at<HTMLInputElement>('yr.sentence.otherLevel')!.checked).toBe(true);
    page.at('yr.sentence.close')!.click();
    await page.settle();
    expect(page.leaving.asking()).toBeDefined();
  });

  it('saves what is typed while the editor closes under its own sentence', async () => {
    const page = await sentence();
    const box = page.at<HTMLTextAreaElement>('yr.sentence.edit')!;
    const type = (words: string) => {
      box.value = words;
      box.dispatchEvent(new Event('input'));
    };
    type('plante gut.');
    page.at('yr.sentence.save')!.click();
    page.at('yr.sentence.close')!.click();
    await page.settle();
    type('plante sehr gut.');
    page.s.answers[0]!(true);
    await page.settle();
    page.leaving.asking()?.(false);
    await page.settle();
    page.s.answers[1]?.(true);
    await page.settle();
    if (page.at('yr.sentence.save')) {
      page.at('yr.sentence.save')!.click();
      await page.settle();
      page.s.answers[1]?.(true);
      await page.settle();
    }
    expect(page.s.sentences).toEqual(['s1 plante gut.', 's1 plante sehr gut.']);
    expect(page.at('yr.sentences.error')).toBeNull();
  });

  it('keeps the sentences that are written while the ones before are saved', async () => {
    const { s, held, api } = await slow();
    const page = await render(SentenceList, api, () => ({
      held,
      template: held.value(),
      block: held.value()!.sections[0]!.blocks[0]!,
    }));
    page.at('yr.sentences.paste')!.click();
    await page.settle();
    const type = async (words: string) => {
      const box = page.at<HTMLTextAreaElement>('yr.paste.text')!;
      box.value = words;
      box.dispatchEvent(new Event('input'));
      await page.settle();
    };
    await type('goss.');
    page.at('yr.paste.add')!.click();
    await type('goss.\njätete.');
    s.answers[0]!(true);
    await page.settle();
    expect(page.at<HTMLTextAreaElement>('yr.paste.text')!.value).toBe('goss.\njätete.');
    page.at('yr.paste.add')!.click();
    await page.settle();
    s.answers[1]!(true);
    await page.settle();
    expect(s.sentences).toEqual(['goss.', 'goss.\njätete.']);
    expect(page.at('yr.paste.text')).toBeNull();
  });

  it('closes a suggestion and leaves no question behind', async () => {
    const { s, held, api } = await slow();
    const page = await render(SuggestionList, api, () => ({ held, template: held.value() }));
    page.at('yr.suggestion.open')!.click();
    await page.settle();
    const title = page.at<HTMLInputElement>('yr.suggestion.title')!;
    title.value = 'Wald';
    title.dispatchEvent(new Event('input'));
    page.at('yr.suggestion.save')!.click();
    page.at('yr.suggestion.cancel')!.click();
    await page.settle();
    expect(TestBed.inject(Leaving).asking()).toBeUndefined();
    s.answers[0]!(true);
    await page.settle();
    expect(TestBed.inject(Leaving).asking()).toBeUndefined();
    expect(page.at('yr.suggestion.name')!.textContent).toBe('Wald');
  });

  it('keeps what is typed into a suggestion while it is being saved, and saves it on the new version', async () => {
    const { s, held, api } = await slow();
    const page = await render(SuggestionList, api, () => ({ held, template: held.value() }));
    page.at('yr.suggestion.open')!.click();
    await page.settle();
    const type = (words: string) => {
      const title = page.at<HTMLInputElement>('yr.suggestion.title')!;
      title.value = words;
      title.dispatchEvent(new Event('input'));
    };
    type('Wald');
    page.at('yr.suggestion.save')!.click();
    await page.settle();
    type('Wald und Wiese');
    s.answers[0]!(true);
    await page.settle();
    expect(page.at<HTMLInputElement>('yr.suggestion.title')!.value).toBe('Wald und Wiese');
    page.at('yr.suggestion.save')!.click();
    await page.settle();
    s.answers[1]!(true);
    await page.settle();
    expect(s.sent.map((r) => [r.title, r.rowVersion])).toEqual([
      ['Wald', 1n],
      ['Wald und Wiese', 2n],
    ]);
    expect(page.at('yr.suggestion.name')!.textContent).toBe('Wald und Wiese');
  });

  it('asks for what is typed while the page waits, and not for what was saved while it waited', async () => {
    await slow();
    TestBed.configureTestingModule({
      providers: [
        Leaving,
        { provide: LearningApi, useValue: { connects: signal(0), connected: signal(true) } },
        { provide: SessionStore, useValue: { me: signal({ userId: 'lukas' }) } },
      ],
    });
    const leaving = TestBed.inject(Leaving);
    const text = (dirty: boolean) => {
      const x = { dirty, answer: undefined as unknown as (saved: boolean) => void };
      leaving.add({
        settle: () => new Promise<boolean>((resolve) => (x.answer = resolve)),
        dirty: () => x.dirty,
        discard: () => undefined,
        enter: () => undefined,
      });
      return x;
    };
    const [late, first] = [text(true), text(true)];
    // The first answer was a refusal, and another save of hers went through before the last one answered.
    let left = leaving.mayLeave();
    first.answer(false);
    first.dirty = false;
    late.dirty = false;
    late.answer(true);
    expect(await left).toBe(true);
    // Saved, and typed again while the other one was still waiting.
    late.dirty = true;
    left = leaving.mayLeave();
    first.answer(true);
    first.dirty = true;
    late.dirty = false;
    late.answer(true);
    await vi.waitFor(() => expect(leaving.asking()).toBeDefined());
    leaving.asking()!(false);
    expect(await left).toBe(false);
  });
});

@Component({
  imports: [BlockPanel],
  template: `
    @for (b of held().value()!.sections[0]!.blocks; track b.blockId) {
      @if (!b.archived) {
        <sk-yr-block [held]="held()" [template]="held().value()!" [block]="b" [removed]="removed()" />
      }
    }
  `,
})
class PanelHost {
  readonly held = input.required<Held<YearReportTemplate>>();
  readonly removed = input.required<(blockId: string) => void>();
}

// UJ-02.S80: whoever removes a block gets the focus on "Wiederherstellen", also when the live change takes the panel away before the answer.
describe('a block that is taken out', () => {
  it('closes only itself, not the one she opened meanwhile', async () => {
    const api = { changes: signal(0), template: () => new Promise(() => undefined) };
    TestBed.overrideComponent(YearReportTemplatePage, { set: { template: '', imports: [] } });
    await render(YearReportTemplatePage, api, () => ({}));
    const page = last!.componentInstance as unknown as {
      chosen: WritableSignal<string>;
      removed(blockId: string): void;
    };
    page.chosen.set('b2');
    page.removed('b1');
    expect(page.chosen()).toBe('b2');
    page.removed('b2');
    expect(page.chosen()).toBe('');
  });

  it('is told to the page although its panel has gone', async () => {
    let archived = false;
    let answer: () => void = () => undefined;
    const held = new Held<YearReportTemplate>(() =>
      Promise.resolve(
        YearReportTemplate.fromPartial({ templateId: 't1', sections: [{ blocks: [{ blockId: 'b1', archived }] }] }),
      ),
    );
    await held.reload();
    const gone: string[] = [];
    const removed = (id: string) => void gone.push(id);
    const api = { archive: () => new Promise<void>((resolve) => (answer = resolve)) };
    const page = await render(PanelHost, api, () => ({ held, removed }));
    page.at('yr.panel.remove')!.click();
    await page.settle();
    page.at('yr.remove.yes')!.click();
    await page.settle();
    archived = true;
    await held.reload();
    await page.settle();
    expect(page.at('yr.panel')).toBeNull();
    answer();
    await page.settle();
    expect(gone).toEqual(['b1']);
  });
});

/** A block of the server whose saves are answered by hand. */
async function blockPanel(kind: YearReportBlockKind, first: Partial<YearReportBlock>) {
  let block = YearReportBlock.fromPartial({ blockId: 'b1', kind, ...first });
  const sent: { change: Partial<YearReportBlock>; answer: (ok: boolean) => void }[] = [];
  const held = new Held<YearReportTemplate>(() =>
    Promise.resolve(YearReportTemplate.fromPartial({ templateId: 't1', sections: [{ blocks: [block] }] })),
  );
  await held.reload();
  const saveBlock = (r: Partial<YearReportBlock> & { mayBeEmpty?: boolean }) =>
    new Promise<void>((resolve, reject) =>
      sent.push({
        change: r,
        answer: (ok) => {
          if (!ok) return reject(new Error('lost'));
          block = YearReportBlock.fromPartial({ ...block, ...r, optional: r.mayBeEmpty ?? block.optional });
          resolve();
        },
      }),
    );
  const page = await render(PanelHost, { saveBlock }, () => ({ held, removed: () => undefined }));
  const answer = async (nth: number, ok = true) => {
    sent[nth]!.answer(ok);
    await page.settle();
  };
  const change = async (id: string, set: (box: HTMLInputElement) => void) => {
    const box = page.at<HTMLInputElement>(id)!;
    set(box);
    box.dispatchEvent(new Event('change'));
    await page.settle();
  };
  return {
    page,
    sent,
    answer,
    change,
    held,
    other: (b: Partial<YearReportBlock>) => (block = YearReportBlock.fromPartial({ ...block, ...b })),
  };
}

describe('the choices of a block', () => {
  it('keep the last beginning: chosen, and chosen back before the answer', async () => {
    const [one, two] = [YearReportBegin.YEAR_REPORT_BEGIN_FIRST_NAME, YearReportBegin.YEAR_REPORT_BEGIN_PRONOUN];
    const s = await blockPanel(YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE, { beginsWith: one });
    const pressed = () => [one, two].filter((x) => s.page.at(`yr.begin-${x}`)!.getAttribute('aria-pressed') === 'true');
    const choose = async (x: YearReportBegin) => {
      s.page.at(`yr.begin-${x}`)!.click();
      await s.page.settle();
    };
    await choose(two);
    expect(pressed()).toEqual([two]);
    await choose(one);
    expect(pressed()).toEqual([one]);
    await s.answer(0);
    expect(pressed()).toEqual([one]);
    await s.answer(1);
    expect(s.sent.map((x) => x.change.beginsWith)).toEqual([two, one]);
    expect([pressed(), s.held.value()!.sections[0]!.blocks[0]!.beginsWith]).toEqual([[one], one]);
    // The same one again is no change; a refused one goes back.
    await choose(one);
    expect(s.sent).toHaveLength(2);
    await choose(two);
    await s.answer(2, false);
    expect(pressed()).toEqual([one]);
    expect(s.page.at('yr.panel.error')).not.toBeNull();
  });

  it('say nothing of a refused choice that a later one took the place of, and say it when another control was saved meanwhile', async () => {
    const s = await blockPanel(YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT, { optional: false });
    const optional = (on: boolean) => s.change('yr.panel.optional', (box) => (box.checked = on));
    await optional(true);
    await optional(false);
    await optional(true);
    await s.answer(0, false);
    await s.answer(1);
    await s.answer(2);
    expect(s.page.at('yr.panel.error')).toBeNull();
    expect(s.page.at<HTMLInputElement>('yr.panel.optional')!.checked).toBe(true);
    await optional(false);
    await s.change('yr.panel.responsible', (who) => (who.value = '1'));
    await s.answer(3, false);
    await s.answer(4);
    expect(s.page.at('yr.panel.error')).not.toBeNull();
  });

  it('follow the length of somebody else after a typed one was put back', async () => {
    const s = await blockPanel(YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT, { maxLength: 900 });
    const field = s.page.at<HTMLInputElement>('yr.panel.length')!;
    for (const text of ['90', '900']) {
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await s.page.settle();
    }
    field.dispatchEvent(new Event('blur'));
    s.other({ maxLength: 700 });
    await s.held.reload();
    await s.page.settle();
    expect(field.value).toBe('700');
    expect(s.sent).toEqual([]);
  });
});

describe('the length of a block', () => {
  it('stays as she types it while the one before is saved, and goes back when it is refused', async () => {
    let maxLength = 900;
    const answers: ((ok: boolean) => void)[] = [];
    const kind = YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT;
    const held = new Held<YearReportTemplate>(() =>
      Promise.resolve(
        YearReportTemplate.fromPartial({
          templateId: 't1',
          sections: [{ blocks: [{ blockId: 'b1', kind, maxLength }] }],
        }),
      ),
    );
    await held.reload();
    const saveBlock = (r: { maxLength: number }) =>
      new Promise<void>((resolve, reject) =>
        answers.push((ok) => {
          if (!ok) return reject(new Error('lost'));
          maxLength = r.maxLength;
          resolve();
        }),
      );
    const page = await render(PanelHost, { saveBlock }, () => ({ held, removed: () => undefined }));
    const field = page.at<HTMLInputElement>('yr.panel.length')!;
    const type = async (text: string, leave = true) => {
      field.value = text;
      field.dispatchEvent(new Event('input'));
      if (leave) field.dispatchEvent(new Event('change'));
      await page.settle();
    };
    await type('500');
    await type('60', false);
    answers[0]!(true);
    await page.settle();
    expect(field.value).toBe('60');
    await type('600');
    answers[1]!(false);
    await page.settle();
    expect(field.value).toBe('500');
  });
});

describe('a field that stands only in one report', () => {
  it('is added with its title and its writer; removing one with a text asks, one that got a text meanwhile is not removed', async () => {
    const calls: unknown[] = [];
    let text = '';
    const report = () =>
      YearReport.fromPartial({
        studentId: 'nora',
        academicYearId: 'y1',
        whole: true,
        teachers: [{ userId: 'petra', name: 'Petra Lang' }],
        sections: [
          {
            sectionId: 'a',
            fields: [{ key: { blockId: 'x1' }, name: 'Velo', extra: true, spans: text ? [{ text }] : [] }],
          },
        ],
      });
    const held = new Held<YearReport>(() => Promise.resolve(report()));
    await held.reload();
    const api = {
      saveExtra: (r: unknown) => Promise.resolve(void calls.push(r)),
      removeExtra: (...r: unknown[]) => Promise.resolve(void calls.push(r)),
    };
    const add = await render(ExtraField, api, () => ({ held, report: held.value(), sectionId: 'a' }));
    add.at('yr.extra.add')!.click();
    await add.settle();
    expect(add.at<HTMLButtonElement>('yr.extra.save')!.disabled).toBe(true);
    const title = add.at<HTMLInputElement>('yr.extra.title')!;
    title.value = ' Werkstatt ';
    title.dispatchEvent(new Event('input'));
    const who = add.at<HTMLSelectElement>('yr.extra.who')!;
    who.value = 'petra';
    who.dispatchEvent(new Event('change'));
    await add.settle();
    add.at('yr.extra.save')!.click();
    await add.settle();
    expect(calls).toEqual([
      {
        studentId: 'nora',
        academicYearId: 'y1',
        extraId: '',
        sectionId: 'a',
        title: 'Werkstatt',
        responsibleUserId: 'petra',
      },
    ]);
    expect(add.at('yr.extra.form')).toBeNull();

    TestBed.resetTestingModule();
    calls.length = 0;
    const shown = held.value()!.sections[0]!.fields[0]!;
    const change = await render(ExtraField, api, () => ({ held, report: held.value(), field: shown }));
    // Somebody wrote in it since the page was drawn.
    text = 'Sie flickte.';
    await held.reload();
    change.at('yr.extra.remove')!.click();
    await change.settle();
    expect(calls).toEqual([]);
    expect(change.at('yr.extra.error')).not.toBeNull();

    TestBed.resetTestingModule();
    const written = await render(ExtraField, api, () => ({
      held,
      report: held.value(),
      field: held.value()!.sections[0]!.fields[0]!,
    }));
    written.at('yr.extra.remove')!.click();
    await written.settle();
    expect(calls).toEqual([]);
    written.at('yr.extra.yes')!.click();
    await written.settle();
    expect(calls).toEqual([['nora', 'y1', 'x1', true]]);
  });
});
