import { TestBed } from '@angular/core/testing';
import { Component, signal } from '@angular/core';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { CompletionRow } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { CompletionApi } from './completion.api';
import { GoalsEditor } from './goals-editor';

// Slice 2F.5: what the editor of the individual learning goals does when a save fails or the limits are broken (UJ-16.S28, E16, E18). The
// editor is judged with an API that rejects, so the typed lines are shown to stay.

const row = (over: Partial<CompletionRow> = {}): CompletionRow =>
  CompletionRow.fromPartial({
    studentId: 's1',
    enrolmentId: 'e1',
    name: 'Jonas Flury',
    goalsOpen: true,
    goals: [
      { text: 'Ich kann eine Holzverbindung herstellen.' },
      { text: 'Ich kann genau messen und anreissen.' },
      { text: 'Ich kann sicher sägen und feilen.' },
    ],
    ...over,
  });

// What the editor's API does in the test that runs: the host provides it from here.
let api: { setGoals: (enrolment: string, goals: string[], toModule: boolean) => Promise<CompletionRow> };

@Component({
  imports: [GoalsEditor],
  providers: [{ provide: CompletionApi, useFactory: () => api }],
  template: `<sk-goals-editor [row]="row()" (closed)="closed.set(closed() + 1)" (saved)="saved.set($event)" />`,
})
class Host {
  readonly row = signal(row());
  readonly closed = signal(0);
  readonly saved = signal<CompletionRow | undefined>(undefined);
}

async function settle(fixture: { detectChanges(): void; whenStable(): Promise<unknown> }) {
  for (let round = 0; round < 4; round++) {
    fixture.detectChanges();
    await fixture.whenStable();
    for (let tick = 0; tick < 5; tick++) await Promise.resolve();
  }
  fixture.detectChanges();
}

async function render(setGoals: (goals: string[], toModule: boolean) => Promise<CompletionRow>, individual = false) {
  api = { setGoals: (_e, g, m) => setGoals(g, m) };
  TestBed.configureTestingModule({});
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('epochs', epochsDictionary);
  const fixture = TestBed.createComponent(Host);
  fixture.componentInstance.row.set(row({ individual }));
  await settle(fixture);
  const el: HTMLElement = fixture.nativeElement;
  const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`);
  const all = (id: string) => [...el.querySelectorAll<HTMLElement>(`[data-e2e="${id}"]`)];
  return {
    host: fixture.componentInstance,
    at,
    all,
    values: () => all('ge.input').map((i) => (i as HTMLInputElement).value),
    type: async (i: number, text: string) => {
      const input = all('ge.input')[i] as HTMLInputElement;
      input.value = text;
      input.dispatchEvent(new Event('input'));
      await settle(fixture);
    },
    click: async (id: string, n = 0) => {
      all(id)[n]!.click();
      await settle(fixture);
    },
  };
}

describe('the editor of the individual learning goals', () => {
  it('starts with the goals of the sheet and saves the lines as typed', async () => {
    const sent: { goals: string[]; toModule: boolean }[] = [];
    const page = await render((goals, toModule) => {
      sent.push({ goals, toModule });
      return Promise.resolve(row({ individual: true }));
    });
    expect(page.values()).toEqual([
      'Ich kann eine Holzverbindung herstellen.',
      'Ich kann genau messen und anreissen.',
      'Ich kann sicher sägen und feilen.',
    ]);
    await page.click('ge.remove', 0);
    await page.type(0, 'Ich kann mit einer Schablone anreissen.');
    await page.click('ge.save');
    expect(sent).toEqual([
      { goals: ['Ich kann mit einer Schablone anreissen.', 'Ich kann sicher sägen und feilen.'], toModule: false },
    ]);
    expect(page.host.closed()).toBe(1);
    expect(page.host.saved()?.individual).toBe(true);
  });

  it('refuses 16 lines and a line of 201 characters without a call, and keeps the input', async () => {
    let calls = 0;
    const page = await render(() => {
      calls += 1;
      return Promise.resolve(row());
    });
    for (let i = 0; i < 13; i++) {
      await page.click('ge.add');
      await page.type(3 + i, `Ziel ${i + 4}`);
    }
    expect(page.all('ge.line')).toHaveLength(16);
    await page.click('ge.save');
    expect(page.at('ge.error.count')!.textContent).toContain('Höchstens 15 Lernziele.');
    for (let i = 0; i < 13; i++) await page.click('ge.remove', 3);
    await page.type(1, 'ä'.repeat(201));
    await page.click('ge.save');
    expect(page.at('ge.error.count')).toBeNull();
    expect(page.all('ge.line')[1]!.textContent).toContain('Höchstens 200 Zeichen.');
    expect(page.all('ge.line')[0]!.textContent).not.toContain('Höchstens 200 Zeichen.');
    expect(page.values()[1]).toBe('ä'.repeat(201));
    expect(calls).toBe(0);
    expect(page.host.closed()).toBe(0);
  });

  it('keeps the typed lines when a save fails, and when the server names the limit', async () => {
    let outcome: Error = new Error('connection closed');
    const page = await render(() => Promise.reject(outcome));
    await page.type(2, 'Ein eigenes Ziel.');
    await page.click('ge.save');
    expect(page.at('ge.failed')).toBeTruthy();
    expect(page.values()[2]).toBe('Ein eigenes Ziel.');
    expect(page.host.closed()).toBe(0);

    outcome = new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'goals_count');
    await page.click('ge.save');
    expect(page.at('ge.failed')).toBeNull();
    expect(page.at('ge.error.count')).toBeTruthy();
    expect(page.values()[2]).toBe('Ein eigenes Ziel.');
  });

  it('offers no reset while the goals are those of the module', async () => {
    const page = await render(() => Promise.resolve(row()));
    expect(page.at('ge.reset')).toBeNull();
  });

  it('resets individual goals as to_module', async () => {
    const sent: boolean[] = [];
    const page = await render((_g, toModule) => {
      sent.push(toModule);
      return Promise.resolve(row());
    }, true);
    await page.click('ge.reset');
    expect(sent).toEqual([true]);
    expect(page.host.closed()).toBe(1);
  });

  it('closes when the completion was recorded meanwhile', async () => {
    const page = await render(() =>
      Promise.reject(new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'completion_recorded')),
    );
    await page.click('ge.save');
    expect(page.host.closed()).toBe(1);
  });
});
