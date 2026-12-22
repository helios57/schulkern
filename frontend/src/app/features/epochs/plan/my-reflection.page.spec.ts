import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { of } from 'rxjs';
import { SelfReflection } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { MyCompletionsApi } from './my-completions.api';
import { MyReflectionPage } from './my-reflection.page';
import { planDictionary } from './plan.i18n';
import { PlanApi } from './plan.api';

// Slice 2F.3: what the self-reflection page does when a save fails. The client queues calls while it reconnects, so a save rejects only
// when the server refuses it or the connection drops with the call in flight; the page is judged here with an API that rejects.

describe('the self-reflection page: a save that fails', () => {
  const reflection = (p: Partial<SelfReflection>) =>
    SelfReflection.fromPartial({
      enrolmentId: 'e1',
      title: 'Holzwerkstatt II',
      canEdit: true,
      answers: ['', '', ''],
      ...p,
    });

  async function render(server: (saves: string[][]) => SelfReflection) {
    const changes = signal(0);
    const calls = { reads: 0, saves: [] as string[][] };
    const outcome: { fail: unknown; gate?: Promise<void> } = { fail: undefined };
    const api = {
      changes,
      reflection: () => {
        calls.reads += 1;
        return Promise.resolve(server(calls.saves));
      },
      save: async (_id: string, _levels: unknown, answers: string[]) => {
        await outcome.gate;
        if (outcome.fail !== undefined) throw outcome.fail as Error;
        calls.saves.push([...answers]);
        return reflection({ answers });
      },
    };
    TestBed.configureTestingModule({
      providers: [
        provideRouter([]),
        { provide: MyCompletionsApi, useValue: api },
        {
          provide: PlanApi,
          useValue: { ensureChildren: () => Promise.resolve(), child: signal(''), children: signal([]) },
        },
        {
          provide: ActivatedRoute,
          useValue: {
            paramMap: of(convertToParamMap({ enrolment: 'e1' })),
            snapshot: { queryParamMap: convertToParamMap({}) },
          },
        },
      ],
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('plan', planDictionary);
    const fixture = TestBed.createComponent(MyReflectionPage);
    const settle = async () => {
      // The page loads and saves through promises: let them run, and draw after each round.
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = <T extends HTMLElement>(id: string) => el.querySelector<T>(`[data-e2e="${id}"]`);
    const type = async (text: string, n = 1) => {
      const field = at<HTMLTextAreaElement>(`rf.answer.${n}`)!;
      field.value = text;
      field.dispatchEvent(new Event('input'));
      await settle();
    };
    const reload = async () => {
      changes.update((n) => n + 1);
      await settle();
    };
    return { at, type, reload, settle, calls, outcome };
  }

  it('keeps what is typed and says Nicht gespeichert, without a reload, and saves it again on the next snapshot', async () => {
    // What the server holds follows the saves that went through.
    const page = await render((saves) => reflection({ answers: saves.at(-1) ?? ['', '', ''] }));
    expect(page.calls.reads).toBe(1);
    page.outcome.fail = new Error('connection closed');
    await page.type('Das Anreissen.');
    expect(page.at<HTMLTextAreaElement>('rf.answer.1')!.value).toBe('Das Anreissen.');
    expect(page.at('rf.status')!.textContent).toContain('Nicht gespeichert');
    expect(page.calls.reads).toBe(1);

    // The connection is back: the stream's snapshot reloads the page, and the typed text is saved, not overwritten by the older state.
    page.outcome.fail = undefined;
    await page.reload();
    expect(page.calls.saves.at(-1)).toEqual(['Das Anreissen.', '', '']);
    expect(page.at<HTMLTextAreaElement>('rf.answer.1')!.value).toBe('Das Anreissen.');
    expect(page.at('rf.status')!.textContent).toContain('Gespeichert');
  });

  it('keeps it also while the server answers an older state before the retry', async () => {
    const page = await render(() => reflection({}));
    page.outcome.fail = new Error('connection closed');
    await page.type('Neu.');
    await page.reload();
    expect(page.at<HTMLTextAreaElement>('rf.answer.1')!.value).toBe('Neu.');
  });

  it('drops what is typed and loads again when the completion was recorded meanwhile (reflection_locked)', async () => {
    let recorded = false;
    const page = await render(() => reflection(recorded ? { recorded: true, answers: ['Vom Server.', '', ''] } : {}));
    recorded = true;
    page.outcome.fail = new GrpcError(GrpcStatus.FAILED_PRECONDITION, 'reflection_locked');
    await page.type('Zu spät.');
    expect(page.calls.reads).toBe(2);
    // The first part is read-only now and shows what the server holds.
    expect(page.at('rf.answer.1')!.tagName).not.toBe('TEXTAREA');
    expect(page.at('rf.answer.1')!.textContent).toContain('Vom Server.');
    expect(page.at('rf.status')!.textContent).not.toContain('Nicht gespeichert');
  });

  it('does not let a load that began before a save overwrite the saved text', async () => {
    let release: (() => void) | undefined;
    const page = await render((saves) => reflection({ answers: saves.at(-1) ?? ['', '', ''] }));
    // The next read is held (it carries the state before the save) and answered only after the save finished.
    const held = new Promise<void>((r) => (release = r));
    const real = TestBed.inject(MyCompletionsApi);
    const read = real.reflection.bind(real);
    real.reflection = async (id: string) => {
      const old = await read(id);
      await held;
      return old;
    };
    await page.reload();
    await page.type('Neu.');
    release!();
    await page.settle();
    expect(page.at<HTMLTextAreaElement>('rf.answer.1')!.value).toBe('Neu.');
  });

  it("shows another person's change that arrived while a save was in flight, once the save has finished", async () => {
    let theirs = '';
    const page = await render((saves) => reflection({ answers: [saves.at(-1)?.[0] ?? '', '', theirs] }));
    let release!: () => void;
    page.outcome.gate = new Promise<void>((r) => (release = r));
    await page.type('Meins.');
    // A guardian wrote the third answer meanwhile; the event reloads the page while the save is still running.
    theirs = 'Von der Mutter.';
    await page.reload();
    release();
    await page.settle();
    expect(page.at<HTMLTextAreaElement>('rf.answer.1')!.value).toBe('Meins.');
    expect(page.at<HTMLTextAreaElement>('rf.answer.3')!.value).toBe('Von der Mutter.');
  });

  // UJ-15.S27 on the phone under load, once: *Keine Antwort.* for the second answer. The live event of the first answer's save
  // reads the page again; the answer of that read (without the second answer) comes only after the second one was typed and saved.
  it('keeps the second answer when the read of the first save comes in after it, also in the next save', async () => {
    const page = await render((saves) => reflection({ answers: saves.at(-1) ?? ['', '', ''] }));
    const real = TestBed.inject(MyCompletionsApi);
    const read = real.reflection.bind(real);
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    await page.type('Das Anreissen.', 1);
    real.reflection = async (id: string) => {
      const old = await read(id);
      await held;
      return old;
    };
    await page.reload();
    real.reflection = read;
    await page.type('Gerade sägen.', 2);
    release();
    await page.settle();
    await page.type('Feilen.', 3);
    expect(page.calls.saves.at(-1)).toEqual(['Das Anreissen.', 'Gerade sägen.', 'Feilen.']);
    expect(page.at<HTMLTextAreaElement>('rf.answer.2')!.value).toBe('Gerade sägen.');
  });

  it('shows the newest read when two reads answer in the other order', async () => {
    let theirs = '';
    const page = await render(() => reflection({ answers: ['', theirs, ''] }));
    const real = TestBed.inject(MyCompletionsApi);
    const read = real.reflection.bind(real);
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    real.reflection = async (id: string) => {
      const old = await read(id);
      await held;
      return old;
    };
    await page.reload();
    // The other guardian writes the second answer; its event reads again, and that read answers first.
    real.reflection = read;
    theirs = 'Vom Vater.';
    await page.reload();
    release();
    await page.settle();
    expect(page.at<HTMLTextAreaElement>('rf.answer.2')!.value).toBe('Vom Vater.');
  });
});
