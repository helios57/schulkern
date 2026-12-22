import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, describe, expect, it } from 'vitest';
import {
  YearReportBlockKind,
  YearReportResponsible,
  YearReportTemplate,
} from '../../../gen/schulkern/learning/v1/year_report_template';
import { I18n } from '../../core/i18n/i18n';
import { Held } from './held';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { PeoplePanel } from './people-panel';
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
    providers: [{ provide: LearningApi, useValue: { ...s, connects: signal(0), connected: signal(true) } }],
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
  });
});
