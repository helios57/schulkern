import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, describe, expect, it } from 'vitest';
import {
  SaveYearReportFieldRequest,
  YearReport,
  YearReportFieldPart,
  YearReportFieldState,
} from '../../../gen/schulkern/learning/v1/year_report';
import {
  YearReportBlockKind,
  YearReportModules,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Held } from './held';
import { fieldName } from './labels';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { Leaving } from './leave';
import { ModuleSettings } from './module-settings';
import { ReportField } from './report-field';

// The fields that come from modules (slice 6B.4; REQ-CUST-ACAD-072; UJ-02.S84-S86, E18, E81): a draft is confirmed as it stands and never when it is
// too long, a suggestion is taken with one click, and a choice the server refused goes back.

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
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      for (const [k, v] of Object.entries(inputs())) fixture.componentRef.setInput(k, v);
      fixture.detectChanges();
      for (let i = 0; i < 20; i++) await Promise.resolve();
    }
  };
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  return { i18n, settle, at: <E extends HTMLElement>(id: string) => el.querySelector<E>(`[data-e2e="${id}"]`) };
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
    let refuse = false;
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
        if (refuse) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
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
    refuse = true;
    await pick('other-level');
    expect(which.value).toBe('deu');
    expect(page.at('yr.modules.error')).not.toBeNull();
  });
});
