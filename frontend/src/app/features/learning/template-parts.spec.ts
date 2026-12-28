import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, describe, expect, it } from 'vitest';
import {
  YearReportBlockKind,
  YearReportResponsible,
  YearReportSigner,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { EndingCard } from './ending-card';
import { Held } from './held';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { Leaving } from './leave';
import { PeoplePanel } from './people-panel';
import { datedText, parseDated, printedDate } from './reports-date';
import { TemplateRead } from './template-read';

// The people of a template and a template to read (slice 6B.2; REQ-CUST-ACAD-069; UJ-02.S80): a refused tick goes back, two quick choices are
// both kept, and a template of an earlier year shows its texts, sentences and people.

const people = ['Daniel Ryser', 'Petra Lang', 'Ruth Ammann'].map((name, i) => ({
  userId: `u${i}`,
  name,
  teacher: true,
  care: false,
  active: true,
}));

function server() {
  const s = {
    team: ['u0'],
    care: false,
    version: 1n,
    refuse: undefined as Error | undefined,
    template: () =>
      YearReportTemplate.fromPartial({
        templateId: 't1',
        language: 'de-CH',
        guide: 'Schreibe in der Vergangenheit.',
        teamTeachers: true,
        teamCare: s.care,
        team: people.filter((p) => s.team.includes(p.userId)),
        rowVersion: s.version,
        sections: [
          {
            sectionId: 'a',
            title: 'Lernen',
            blocks: [
              {
                blockId: 'b1',
                name: 'Ziele',
                kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE,
                responsible: YearReportResponsible.YEAR_REPORT_RESPONSIBLE_COACH,
                sentences: [
                  { sentenceId: 's1', text: 'plante gut.' },
                  { sentenceId: 's2', text: 'entfernt', archived: true },
                ],
              },
              {
                blockId: 'b2',
                name: 'Text der Schule',
                kind: YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_STANDARD_TEXT,
                text: 'Im Juni war {Vorname} im Wald.',
              },
            ],
          },
          { sectionId: 'z', title: 'Entfernter Abschnitt', archived: true, blocks: [] },
        ],
      }),
    people: () => Promise.resolve({ people, proposedUserIds: ['u1'] }),
    saveTeam: (r: { rowVersion: bigint; care: boolean; userIds: string[] }) => {
      if (s.refuse) return Promise.reject(s.refuse);
      if (r.rowVersion !== s.version) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
      s.team = r.userIds;
      s.care = r.care;
      s.version++;
      return Promise.resolve();
    },
  };
  return s;
}

async function render<T>(component: new () => T, s: ReturnType<typeof server>, held?: Held<YearReportTemplate>) {
  TestBed.configureTestingModule({
    providers: [
      { provide: LearningApi, useValue: { ...s, connects: signal(0), connected: signal(true) } },
      { provide: Leaving, useValue: { add: () => ({ gone: () => undefined, done: () => undefined }) } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('learning', learningDictionary);
  const fixture = TestBed.createComponent(component);
  const settle = async () => {
    for (let round = 0; round < 6; round++) {
      fixture.componentRef.setInput('template', held?.value() ?? s.template());
      fixture.detectChanges();
      for (let i = 0; i < 20; i++) await Promise.resolve();
    }
  };
  if (held) fixture.componentRef.setInput('held', held);
  await settle();
  const el: HTMLElement = fixture.nativeElement;
  return { el, settle, at: <E extends HTMLElement>(id: string) => el.querySelector<E>(`[data-e2e="${id}"]`)! };
}

afterEach(() => TestBed.resetTestingModule());

describe('the team of a template', () => {
  it('puts a tick back that the server refused, and says so', async () => {
    const s = server();
    const held = new Held<YearReportTemplate>(() => Promise.resolve(s.template()));
    await held.reload();
    const page = await render(PeoplePanel, s, held);
    s.refuse = new Error('offline');
    const care = page.at<HTMLInputElement>('yr.team.care');
    care.click();
    expect(care.checked).toBe(true);
    await page.settle();
    expect(care.checked).toBe(false);
    expect(page.at('yr.team.error').textContent).toContain('Nicht gespeichert.');
    s.refuse = undefined;
    care.click();
    await page.settle();
    expect(care.checked).toBe(true);
    expect(s.care).toBe(true);
  });

  it('keeps both of two quick choices', async () => {
    const s = server();
    const held = new Held<YearReportTemplate>(() => Promise.resolve(s.template()));
    await held.reload();
    const page = await render(PeoplePanel, s, held);
    const add = page.at<HTMLSelectElement>('yr.person.add');
    for (const id of ['u1', 'u2']) {
      add.value = id;
      add.dispatchEvent(new Event('change'));
    }
    await page.settle();
    expect(s.team).toEqual(['u0', 'u1', 'u2']);
    expect(page.el.querySelector('[data-e2e="yr.team.error"]')).toBeNull();
  });
});

describe('the end of the reports', () => {
  it('saves who signs, shows the line and the date only then, and puts a refused choice back', async () => {
    const sent: object[] = [];
    let refuse = false;
    let now = YearReportTemplate.fromPartial({
      templateId: 't1',
      rowVersion: 3n,
      signer: YearReportSigner.YEAR_REPORT_SIGNER_NOBODY,
      dated: { day: { year: 2027, month: 7, day: 1 }, monthOnly: true },
    });
    const s = {
      ...server(),
      template: () => now,
      saveTemplate: (r: { signer?: YearReportSigner }) => {
        sent.push(r);
        if (refuse) return Promise.reject(new Error('no connection'));
        now = { ...now, signer: r.signer ?? now.signer };
        return Promise.resolve({ version: 4n, at: undefined });
      },
    };
    const held = new Held<YearReportTemplate>(() => Promise.resolve(now));
    await held.reload();
    const page = await render(EndingCard, s, held);
    expect(page.at('yr.ending.line')).toBeNull();
    const choice = page.at<HTMLSelectElement>('yr.ending.signer');
    const choose = async (signer: YearReportSigner) => {
      choice.value = String(signer);
      choice.dispatchEvent(new Event('change'));
      await page.settle();
    };
    await choose(YearReportSigner.YEAR_REPORT_SIGNER_LEADERSHIP);
    expect(sent).toEqual([{ templateId: 't1', rowVersion: 3n, signer: 2 }]);
    expect(page.at('yr.ending.line')).not.toBeNull();
    expect(page.at('yr.ending.date').textContent).toContain('Datum: Juli 2027.');
    refuse = true;
    await choose(YearReportSigner.YEAR_REPORT_SIGNER_COACH);
    expect(page.at('yr.ending.error')).not.toBeNull();
    expect(choice.value).toBe('2');
  });

  it('says nothing of a refused choice once the one after it is saved', async () => {
    let now = YearReportTemplate.fromPartial({ templateId: 't1', signer: YearReportSigner.YEAR_REPORT_SIGNER_NOBODY });
    const answers: ((ok: boolean) => void)[] = [];
    const s = {
      ...server(),
      template: () => now,
      saveTemplate: (r: { signer: YearReportSigner }) =>
        new Promise<void>((resolve, reject) =>
          answers.push((ok) => {
            if (!ok) return reject(new Error('lost'));
            now = { ...now, signer: r.signer };
            resolve();
          }),
        ),
    };
    const held = new Held<YearReportTemplate>(() => Promise.resolve(now));
    await held.reload();
    const page = await render(EndingCard, s, held);
    const choice = page.at<HTMLSelectElement>('yr.ending.signer');
    for (const signer of [
      YearReportSigner.YEAR_REPORT_SIGNER_LEADERSHIP,
      YearReportSigner.YEAR_REPORT_SIGNER_COACH,
      YearReportSigner.YEAR_REPORT_SIGNER_LEADERSHIP,
    ]) {
      choice.value = String(signer);
      choice.dispatchEvent(new Event('change'));
    }
    for (const [nth, ok] of [false, true, true].entries()) {
      await page.settle();
      answers[nth]!(ok);
    }
    await page.settle();
    expect(page.at('yr.ending.error')).toBeNull();
    expect(choice.value).toBe(String(YearReportSigner.YEAR_REPORT_SIGNER_LEADERSHIP));
  });

  it('reads a day, a month in numbers and a month by its name', () => {
    const month = { day: { year: 2027, month: 7, day: 1 }, monthOnly: true };
    expect(parseDated('de-CH', '9.7.2027')).toEqual({ day: { year: 2027, month: 7, day: 9 }, monthOnly: false });
    for (const [locale, text] of [
      ['de-CH', '07.2027'],
      ['de-CH', ' juli  2027 '],
      ['fr-CH', 'juillet 2027'],
      ['it-CH', 'luglio 2027'],
      ['en', 'July 2027'],
    ] as const)
      expect(parseDated(locale, text)).toEqual(month);
    for (const text of ['', '13.2027', '31.02.2027', 'Juli', 'Juli 27', '7.27'])
      expect(parseDated('de-CH', text)).toBeUndefined();
    expect([datedText('de-CH', month), datedText('en', undefined)]).toEqual(['Juli 2027', '']);
  });

  it('writes a date as the report has it, in its language', () => {
    const on = (day: number, monthOnly = false) => ({ day: { year: 2027, month: 7, day }, monthOnly });
    expect(['de-CH', 'fr-CH', 'it-CH', 'en'].map((l) => [printedDate(l, on(9)), printedDate(l, on(1))])).toEqual([
      ['9. Juli 2027', '1. Juli 2027'],
      ['le 9 juillet 2027', 'le 1er juillet 2027'],
      ['9 luglio 2027', '1° luglio 2027'],
      ['9 July 2027', '1 July 2027'],
    ]);
    expect([printedDate('fr-CH', on(1, true)), printedDate('de-CH', undefined)]).toEqual(['juillet 2027', '']);
  });
});

describe('a template of an earlier year', () => {
  it('shows its texts, sentences, team and guide, and nothing that was taken out', async () => {
    const page = await render(TemplateRead, server());
    const text = page.el.textContent;
    for (const x of [
      'Lernen',
      'plante gut.',
      'Im Juni war {Vorname} im Wald.',
      'Daniel Ryser',
      'Schreibe in der Vergangenheit.',
    ])
      expect(text).toContain(x);
    expect(text).not.toContain('entfernt');
    expect(text).not.toContain('Entfernter Abschnitt');
    expect(page.el.querySelector('button, input, textarea')).toBeNull();
    expect(page.at('yr.read.end').textContent).toMatch(/Es unterschreibt: Niemand\s*$/);
  });

  it('shows who signs, the line and the date', async () => {
    const s = server();
    const plain = s.template;
    s.template = () => ({
      ...plain(),
      signer: YearReportSigner.YEAR_REPORT_SIGNER_COACH,
      signLine: 'für das Team',
      dated: { day: { year: 2027, month: 7, day: 9 }, monthOnly: false },
    });
    const text = (await render(TemplateRead, s)).at('yr.read.end').textContent;
    for (const x of ['Es unterschreibt: Coach des Kindes', 'für das Team', '9. Juli 2027']) expect(text).toContain(x);
  });
});
