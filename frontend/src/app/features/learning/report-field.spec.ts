import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { RouterStateSnapshot, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import {
  SaveYearReportFieldRequest,
  YearReport,
  YearReportFieldState,
} from '../../../gen/schulkern/learning/v1/year_report';
import { YearReportBlockKind } from '../../../gen/schulkern/learning/v1/year_report_template';
import { peopleDictionary } from '../../core/people/people.i18n';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Unsaved } from '../../core/unsaved';
import { Held } from './held';
import { LearningApi } from './learning.api';
import { learningDictionary } from './learning.i18n';
import { LeaveAsk, Leaving, leaveLearning } from './leave';
import { ReportField } from './report-field';

// The fields of a report under several hands (slice 6B.2; REQ-CUST-ACAD-071; UJ-02.S82, E80): nothing typed goes without a word, no live change
// touches a text somebody is in, no text lands in another child's report, and nobody conflicts with her own save.

type Change = Omit<SaveYearReportFieldRequest, 'idempotencyKey'>;

const SENTENCE = 'Sie setzte sich eigene Ziele.';

/** The server: the reports of two children with a sentence and a free text, and what it refuses. */
class Server {
  readonly texts = new Map<string, { text: string; version: bigint; by: string; omitted: boolean; edited: boolean }>();
  readonly saves: { student: string; block: string; change: Change['change'] }[] = [];
  refuse: Error | undefined;
  readonly connected = signal(true);
  /** Reads find no connection. */
  gone = false;
  /** Blocks the school took out of the template meanwhile. */
  readonly removed = new Set<string>();
  /** Holds the answers of the saves until it is called. */
  gate: Promise<void> = Promise.resolve();
  student = 'julia';

  field(student: string, block: string) {
    const id = `${student}/${block}`;
    if (!this.texts.has(id))
      this.texts.set(id, {
        text: block === 'goals' ? SENTENCE : '',
        version: 0n,
        by: '',
        omitted: false,
        edited: false,
      });
    return this.texts.get(id)!;
  }

  /** Another person saves. */
  foreign(student: string, block: string, text: string): void {
    const f = this.field(student, block);
    Object.assign(f, { text, version: f.version + 1n, by: 'Petra Lang', edited: block === 'goals' });
  }

  report(student: string): YearReport {
    const one = (block: string, kind: YearReportBlockKind) => {
      const f = this.field(student, block);
      return {
        key: { blockId: block },
        kind,
        name: block,
        state: f.omitted
          ? YearReportFieldState.YEAR_REPORT_FIELD_STATE_OMITTED
          : f.text
            ? YearReportFieldState.YEAR_REPORT_FIELD_STATE_WRITTEN
            : YearReportFieldState.YEAR_REPORT_FIELD_STATE_OPEN,
        spans: f.text && !f.omitted ? [{ text: f.text, filled: false }] : [],
        adapted: f.edited,
        maxLength: 60,
        rowVersion: f.version,
        updatedByName: f.by,
        choices: block === 'goals' ? [{ sentenceId: 's1', text: SENTENCE }] : [],
      };
    };
    return YearReport.fromPartial({
      studentId: student,
      academicYearId: 'y1',
      firstName: student,
      sections: [
        {
          sectionId: 'a',
          fields: [
            one('goals', YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_SENTENCE),
            one('closing', YearReportBlockKind.YEAR_REPORT_BLOCK_KIND_FREE_TEXT),
          ].filter((f) => !this.removed.has(f.key.blockId)),
        },
      ],
    });
  }

  /** A read answers with what was there when it was asked, after the way back: later than a save that is asked meanwhile could begin. */
  async read(student: string): Promise<YearReport> {
    if (this.gone) throw new Error('offline');
    const answer = this.report(student);
    for (let i = 0; i < 40; i++) await Promise.resolve();
    return answer;
  }

  async save(r: Change, stop?: AbortSignal) {
    // As the client: what is taken back while it waits is never sent.
    await Promise.race([
      this.gate,
      new Promise((_, reject) => stop?.addEventListener('abort', () => reject(new Error('taken back')))),
    ]);
    if (this.refuse) throw this.refuse;
    const block = r.key!.blockId;
    if (this.removed.has(block)) throw new GrpcError(GrpcStatus.INVALID_ARGUMENT, 'field');
    const f = this.field(r.studentId, block);
    if (r.rowVersion !== f.version) throw new GrpcError(GrpcStatus.ABORTED, 'stale');
    this.saves.push({ student: r.studentId, block, change: r.change });
    if (r.change?.$case === 'text') Object.assign(f, { text: r.change.text, omitted: false, edited: true });
    if (r.change?.$case === 'omit') f.omitted = r.change.omit;
    if (r.change?.$case === 'reset') Object.assign(f, { text: SENTENCE, edited: false });
    if (r.change?.$case === 'sentenceId') Object.assign(f, { text: SENTENCE, edited: false, omitted: false });
    Object.assign(f, { version: f.version + 1n, by: 'Daniel Ryser' });
    return { version: f.version, at: new Date('2027-06-07T12:02:00Z') };
  }
}

let server: Server;

@Component({
  imports: [LeaveAsk, ReportField],
  template: `
    <sk-yr-leave />
    @if (held.value(); as shown) {
      @for (r of [shown]; track r.studentId + r.academicYearId) {
        @for (f of r.sections[0]!.fields; track f.key?.blockId) {
          <sk-yr-field
            [held]="held"
            [report]="r"
            [field]="f"
            personLink=""
            [attr.data-name]="f.name"
            (kept)="kept.set(f.name, $event)"
          />
        }
      }
    }
    <button data-e2e="elsewhere">x</button>
  `,
})
class Host {
  readonly student = signal('julia');
  /** Whom a page with a search leaves in its place. */
  readonly kept = new Map<string, boolean>();
  readonly held = new Held<YearReport>(() => server.read(this.student()));
}

/** Who is signed in at this screen. */
const me = signal<{ userId: string } | null>({ userId: 'daniel' });

async function render() {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      Leaving,
      {
        provide: LearningApi,
        useFactory: () => ({
          connects: signal(0),
          connected: server.connected,
          saveField: (r: Change, stop?: AbortSignal) => server.save(r, stop),
          end: () => undefined,
        }),
      },
      { provide: SessionStore, useValue: { me } },
    ],
  });
  const i18n = TestBed.inject(I18n);
  await i18n.use('de-CH');
  await i18n.register('learning', learningDictionary);
  await i18n.register('people', peopleDictionary);
  const fixture = TestBed.createComponent(Host);
  const el: HTMLElement = fixture.nativeElement;
  document.body.append(el);
  const settle = async () => {
    for (let round = 0; round < 8; round++) {
      fixture.detectChanges();
      for (let i = 0; i < 16; i++) await Promise.resolve();
    }
  };
  const host = fixture.componentInstance;
  await host.held.reload();
  await settle();
  const at = <T extends HTMLElement = HTMLElement>(name: string, id: string) =>
    el.querySelector<T>(`[data-name="${name}"] [data-e2e="${id}"]`);
  return {
    host,
    settle,
    at,
    top: (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`),
    box: (name: string) => at<HTMLTextAreaElement>(name, 'yr.field.text'),
    leaving: TestBed.inject(Leaving),
    type: async (name: string, text: string) => {
      const box = at<HTMLTextAreaElement>(name, 'yr.field.text')!;
      box.focus();
      box.value = text;
      box.dispatchEvent(new Event('input'));
      await settle();
    },
    click: async (name: string, id: string) => {
      at(name, id)!.click();
      await settle();
    },
    /** A live event: the page reads again. */
    live: async () => {
      await host.held.reload();
      await settle();
    },
  };
}

beforeEach(() => {
  server = new Server();
  me.set({ userId: 'daniel' });
  vi.useFakeTimers({ toFake: ['setTimeout', 'clearTimeout'] });
});
afterEach(() => {
  vi.useRealTimers();
  document.querySelectorAll('[ng-version]').forEach((e) => e.remove());
});

describe('a field of a report', () => {
  it('saves before *Fertig bearbeitet* closes it, and says when', async () => {
    const page = await render();
    await page.click('goals', 'yr.field.edit');
    expect(document.activeElement).toBe(page.box('goals'));
    await page.type('goals', 'Sie plante gut.');
    expect(server.saves).toEqual([]);
    await page.click('goals', 'yr.field.done');
    expect(server.saves).toHaveLength(1);
    expect(page.box('goals')).toBeNull();
    expect(page.at('goals', 'yr.field.shown')!.textContent).toContain('Sie plante gut.');
    expect(document.activeElement).toBe(page.at('goals', 'yr.field.edit'));
  });

  it('stays open with the reason when the text is too long, refused or changed by somebody else', async () => {
    const page = await render();
    await page.click('goals', 'yr.field.edit');
    await page.type('goals', 'x'.repeat(61));
    await page.click('goals', 'yr.field.done');
    expect(page.box('goals')!.value).toHaveLength(61);
    expect(page.at('goals', 'yr.field.text.error')!.textContent).toContain('Höchstens 60 Zeichen.');
    // *Anderer Satz* takes nothing away either.
    await page.click('goals', 'yr.field.other');
    expect(page.box('goals')).not.toBeNull();

    server.refuse = new Error('offline');
    await page.type('goals', 'kurz');
    await page.click('goals', 'yr.field.done');
    expect(page.box('goals')!.value).toBe('kurz');
    expect(page.at('goals', 'yr.field.text.status')!.textContent).toContain('Noch nicht gespeichert.');
    server.refuse = undefined;

    server.foreign('julia', 'goals', 'Text von Petra.');
    await page.type('goals', 'mein Text');
    await page.click('goals', 'yr.field.done');
    expect(page.box('goals')!.value).toBe('mein Text');
    expect(page.at('goals', 'yr.field.text.other')!.textContent).toBe('Text von Petra.');
    expect(server.field('julia', 'goals').text).toBe('Text von Petra.');
    await page.click('goals', 'yr.field.text.keep');
    await page.click('goals', 'yr.field.done');
    expect(server.field('julia', 'goals').text).toBe('mein Text');
    expect(page.box('goals')).toBeNull();
  });

  it('never replaces the text somebody is in, also while she has typed nothing: it is offered', async () => {
    const page = await render();
    page.box('closing')!.focus();
    await page.settle();
    server.foreign('julia', 'closing', 'Text von Petra.');
    await page.live();
    expect(page.box('closing')!.value).toBe('');
    expect(page.at('closing', 'yr.field.text.conflict')!.textContent).toContain(
      'Petra Lang hat diesen Text eben geändert.',
    );
    expect(page.at('closing', 'yr.field.text.keep')).toBeNull();
    // She leaves without a word of her own: the new text stands there.
    page.top('elsewhere')!.focus();
    await page.settle();
    expect(page.box('closing')!.value).toBe('Text von Petra.');
    expect(server.saves).toEqual([]);
  });

  it('keeps an opened editor on the screen when somebody else leaves the field out', async () => {
    const page = await render();
    await page.click('goals', 'yr.field.edit');
    page.top('elsewhere')!.focus();
    const f = server.field('julia', 'goals');
    Object.assign(f, { omitted: true, version: 1n, by: 'Petra Lang' });
    await page.live();
    expect(page.box('goals')!.value).toBe(SENTENCE);
    expect(page.at('goals', 'yr.field.text.conflict')).not.toBeNull();
  });

  it('says that it is to stay in its place while somebody writes in it or a text is not saved', async () => {
    const page = await render();
    expect([...page.host.kept.values()]).toEqual([false, false]);
    await page.type('closing', 'Gut gemacht.');
    expect(page.host.kept.get('closing')).toBe(true);
    server.refuse = new Error('offline');
    page.top('elsewhere')!.focus();
    await page.settle();
    expect(page.host.kept.get('closing')).toBe(true);
    server.refuse = undefined;
    await page.type('closing', 'Gut gemacht!');
    page.top('elsewhere')!.focus();
    await page.settle();
    expect(page.host.kept.get('closing')).toBe(false);
  });

  it('does not conflict with her own save that is still on its way', async () => {
    const page = await render();
    await page.click('goals', 'yr.field.edit');
    let open = () => undefined as void;
    server.gate = new Promise((resolve) => (open = resolve));
    await page.type('goals', 'Sie plante gut.');
    page.top('elsewhere')!.focus();
    await page.settle();
    expect(server.saves).toEqual([]);
    page.at('goals', 'yr.field.omit')!.click();
    await page.settle();
    open();
    await page.settle();
    expect(server.saves.map((s) => s.change?.$case)).toEqual(['text', 'omit']);
    expect(page.at('goals', 'yr.field.error')).toBeNull();
    expect(server.field('julia', 'goals').omitted).toBe(true);
  });

  it('does not conflict with her own save either when the read after it failed', async () => {
    const page = await render();
    await page.type('closing', 'Gut gemacht.');
    server.gone = true;
    page.top('elsewhere')!.focus();
    await page.settle();
    expect(server.field('julia', 'closing').text).toBe('Gut gemacht.');
    server.gone = false;
    await page.click('closing', 'yr.field.omit');
    expect(page.at('closing', 'yr.field.error')).toBeNull();
    expect(server.field('julia', 'closing').omitted).toBe(true);
  });

  it('keeps her words to copy when somebody took the field out of the template meanwhile', async () => {
    const page = await render();
    await page.type('closing', 'Gut gemacht, Julia.');
    server.removed.add('closing');
    await page.live();
    expect(page.box('closing')).toBeNull();
    expect(page.top('yr.lost')!.textContent).toContain('«closing»');
    expect(page.top('yr.lost.text')!.textContent).toBe('Gut gemacht, Julia.');
    page.top('yr.lost.close')!.click();
    await page.settle();
    expect(page.top('yr.lost')).toBeNull();
  });

  it('takes the edited words back without saving them once more', async () => {
    const page = await render();
    await page.click('goals', 'yr.field.edit');
    await page.type('goals', 'Sie plante gut.');
    await page.click('goals', 'yr.field.done');
    await page.click('goals', 'yr.field.edit');
    await page.type('goals', 'noch etwas');
    await page.click('goals', 'yr.field.reset');
    await vi.advanceTimersByTimeAsync(5000);
    await page.settle();
    expect(server.saves.map((s) => s.change?.$case)).toEqual(['text', 'reset']);
    expect(page.at('goals', 'yr.field.shown')!.textContent).toContain(SENTENCE);
  });

  it('writes the words typed for one child into her report, also when the page goes on to another', async () => {
    const page = await render();
    await page.type('closing', 'Gut gemacht, Julia.');
    page.host.student.set('levin');
    page.host.held.reset();
    await page.live();
    await page.settle();
    expect(server.field('julia', 'closing').text).toBe('Gut gemacht, Julia.');
    expect(server.field('levin', 'closing').text).toBe('');
    expect(page.box('closing')!.value).toBe('');
    await page.type('closing', 'Gut gemacht, Levin.');
    await vi.advanceTimersByTimeAsync(1000);
    await page.settle();
    expect(server.field('levin', 'closing').text).toBe('Gut gemacht, Levin.');
    expect(server.field('julia', 'closing').text).toBe('Gut gemacht, Julia.');
  });
});

describe('without a connection', () => {
  const AWAY = 'Gerade keine Verbindung.';

  it('says so instead of waiting, and keeps the words', async () => {
    const page = await render();
    server.gate = new Promise(() => undefined);
    await page.click('goals', 'yr.field.edit');
    await page.type('goals', 'Meine Worte.');
    server.connected.set(false);
    for (const act of ['yr.field.done', 'yr.field.other', 'yr.field.omit']) {
      await page.click('goals', act);
      expect(page.at('goals', 'yr.field.error')?.textContent, act).toContain(AWAY);
      expect(page.box('goals')!.value).toBe('Meine Worte.');
    }
    await page.click('closing', 'yr.field.omit');
    expect(page.at('closing', 'yr.field.error')!.textContent).toContain(AWAY);
    // It is back: the hint goes, and the actions work.
    server.connected.set(true);
    server.gate = Promise.resolve();
    await page.settle();
    expect(page.at('closing', 'yr.field.error')).toBeNull();
    await page.click('closing', 'yr.field.omit');
    expect(server.field('julia', 'closing').omitted).toBe(true);
  });

  it('says so too when it goes while an action waits for its answer', async () => {
    const page = await render();
    server.gate = new Promise(() => undefined);
    await page.click('closing', 'yr.field.omit');
    expect(page.at('closing', 'yr.field.error')).toBeNull();
    server.connected.set(false);
    await page.settle();
    expect(page.at('closing', 'yr.field.error')!.textContent).toContain(AWAY);
  });
});

describe('signing out', () => {
  /** The words of a field that somebody took away meanwhile. */
  async function withLostWords() {
    const page = await render();
    server.refuse = new Error('offline');
    await page.type('closing', 'Vertrauliche Worte.');
    server.removed.add('closing');
    await page.live();
    expect(page.top('yr.lost.text')!.textContent).toBe('Vertrauliche Worte.');
    return page;
  }

  it('takes the words that were kept off the screen before the next person signs in', async () => {
    const page = await withLostWords();
    me.set(null);
    await page.settle();
    expect(page.top('yr.lost')).toBeNull();
  });

  it('shows the next person nothing, also when the server never heard of the sign-out', async () => {
    const page = await withLostWords();
    me.set({ userId: 'petra' });
    await page.settle();
    expect(page.top('yr.lost')).toBeNull();
  });

  it('neither keeps nor sends what still waits', async () => {
    const page = await render();
    server.connected.set(false);
    let back: () => void = () => undefined;
    server.gate = new Promise((resolve) => (back = resolve));
    await page.type('closing', 'Vertrauliche Worte.');
    page.box('closing')!.blur();
    await page.settle();
    // She goes without saving, and the server is not reached: the page still knows her.
    const asked = TestBed.inject(Unsaved).mayLeave();
    await page.settle();
    page.top('yr.leave.go')!.click();
    expect(await asked).toBe(true);
    await page.type('closing', 'Noch ein Wort.');
    TestBed.inject(Unsaved).release();
    const leave = TestBed.runInInjectionContext(() =>
      leaveLearning(null, {} as never, {} as never, { url: '/login' } as RouterStateSnapshot),
    );
    expect(leave).toBe(true);
    server.removed.add('closing');
    await page.live();
    // Another person signs in on the same page, and the connection is back.
    me.set({ userId: 'petra' });
    server.connected.set(true);
    back();
    await page.settle();
    expect(page.top('yr.lost')).toBeNull();
    expect(server.saves).toEqual([]);
  });
});

describe('leaving the page', () => {
  it('sends nothing any more after *Ohne Speichern weiter*, also when the connection is back', async () => {
    const page = await render();
    let back: () => void = () => undefined;
    server.gate = new Promise((resolve) => (back = resolve));
    await page.type('closing', 'Doch nicht.');
    page.box('closing')!.blur();
    server.connected.set(false);
    const go = page.leaving.mayLeave();
    await page.settle();
    page.top('yr.leave.go')!.click();
    expect(await go).toBe(true);
    server.connected.set(true);
    back();
    await page.settle();
    expect(server.saves).toEqual([]);
    // The field goes on as if nothing had been typed.
    server.gate = Promise.resolve();
    await page.type('closing', 'Gut gemacht.');
    const leave = page.leaving.mayLeave();
    await page.settle();
    expect(await leave).toBe(true);
    expect(server.field('julia', 'closing').text).toBe('Gut gemacht.');
  });

  it('takes the question off the screen when there is nothing to ask any more', async () => {
    const page = await render();
    server.refuse = new Error('offline');
    await page.type('closing', 'Gut gemacht.');
    const first = page.leaving.mayLeave();
    await page.settle();
    expect(page.top('yr.leave')).not.toBeNull();
    server.refuse = undefined;
    const second = page.leaving.mayLeave();
    await page.settle();
    expect(await second).toBe(true);
    expect(await first).toBe(false);
    expect(page.top('yr.leave')).toBeNull();
  });

  it('saves what is typed and asks nothing', async () => {
    const page = await render();
    await page.type('closing', 'Gut gemacht.');
    const leave = page.leaving.mayLeave();
    await page.settle();
    expect(await leave).toBe(true);
    expect(server.field('julia', 'closing').text).toBe('Gut gemacht.');
  });

  it('waits for no answer without a connection: it says so, and asks', async () => {
    const page = await render();
    server.gate = new Promise(() => undefined);
    await page.type('closing', 'Gut gemacht.');
    // The connection goes while the page waits for the answer.
    const stay = page.leaving.mayLeave();
    await page.settle();
    expect(page.at('closing', 'yr.field.text.status')!.textContent).toContain('Wird gespeichert');
    server.connected.set(false);
    await page.settle();
    expect(page.at('closing', 'yr.field.text.status')!.textContent).toContain('Noch nicht gespeichert.');
    page.top('yr.leave.stay')!.click();
    await page.settle();
    expect(await stay).toBe(false);
    const again = page.leaving.mayLeave();
    await page.settle();
    page.top('yr.leave.go')!.click();
    await page.settle();
    expect(await again).toBe(true);
  });

  it('asks once for two attempts, and the last one gets the answer', async () => {
    const page = await render();
    server.refuse = new Error('offline');
    await page.type('closing', 'Gut gemacht.');
    const first = page.leaving.mayLeave();
    await page.settle();
    const second = page.leaving.mayLeave();
    await page.settle();
    expect(await first).toBe(false);
    expect(page.top('yr.leave')).not.toBeNull();
    page.top('yr.leave.go')!.click();
    await page.settle();
    expect(await second).toBe(true);
    expect(page.top('yr.leave')).toBeNull();
  });

  it('opens the section of the text that is not saved', async () => {
    const page = await render();
    const box = page.box('closing')!;
    const section = document.createElement('details');
    box.closest('sk-yr-field')!.before(section);
    section.append(box.closest('sk-yr-field')!);
    server.refuse = new Error('offline');
    section.open = true;
    await page.type('closing', 'Gut gemacht.');
    section.open = false;
    const stay = page.leaving.mayLeave();
    await page.settle();
    page.top('yr.leave.stay')!.click();
    await page.settle();
    expect(await stay).toBe(false);
    expect(section.open).toBe(true);
    expect(document.activeElement).toBe(box);
  });

  it('never holds a sign-out', () => {
    const asked = vi.fn(() => Promise.resolve(false));
    TestBed.configureTestingModule({
      providers: [
        { provide: Leaving, useValue: { mayLeave: asked, signedOut: () => false } },
        { provide: LearningApi, useValue: {} },
        { provide: SessionStore, useValue: { me: signal({}) } },
      ],
    });
    const to = (url: string) =>
      TestBed.runInInjectionContext(() =>
        leaveLearning(null, {} as never, {} as never, { url } as RouterStateSnapshot),
      );
    expect(to('/login')).toBe(true);
    expect(to('/demo')).toBe(true);
    expect(asked).not.toHaveBeenCalled();
    void to('/year-reports');
    expect(asked).toHaveBeenCalledOnce();
  });

  it('asks before words go that could not be saved', async () => {
    const page = await render();
    server.refuse = new Error('offline');
    await page.type('closing', 'Gut gemacht.');
    const stay = page.leaving.mayLeave();
    await page.settle();
    expect(page.top('yr.leave')!.textContent).toContain('Dein Text geht verloren');
    // The browser is asked to hold the window too.
    const closing = new Event('beforeunload', { cancelable: true });
    window.dispatchEvent(closing);
    expect(closing.defaultPrevented).toBe(true);
    expect(document.activeElement).toBe(page.top('yr.leave.stay'));
    page.top('yr.leave.stay')!.click();
    await page.settle();
    expect(await stay).toBe(false);
    expect(page.top('yr.leave')).toBeNull();
    expect(page.box('closing')!.value).toBe('Gut gemacht.');
    expect(document.activeElement).toBe(page.box('closing'));
    const go = page.leaving.mayLeave();
    await page.settle();
    page.top('yr.leave.go')!.click();
    await page.settle();
    expect(await go).toBe(true);
    expect(server.saves).toEqual([]);
  });
});
