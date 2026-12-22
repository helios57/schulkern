import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { CompletionStatus, SelfModuleCompletion } from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { CompletionApi } from '../teacher/completion.api';
import { epochsDictionary } from '../epochs.i18n';
import { SelfCompletion } from './self-completion';

// The block *Abschluss* of a self module: a load that began before a save must not overwrite what the coach recorded.

describe('the self module completion: a stale load', () => {
  it('does not overwrite the recorded choice when the load answers after the save', async () => {
    const changes = signal(0);
    const open = SelfModuleCompletion.fromPartial({ selfModuleId: 'sm1', canRecord: true });
    const recorded = { current: open };
    const api = {
      changes,
      getSelf: () => Promise.resolve(open),
      recordSelf: (_id: string, status: CompletionStatus, comment: string) =>
        Promise.resolve((recorded.current = SelfModuleCompletion.fromPartial({ ...open, status, comment }))),
    };
    TestBed.overrideComponent(SelfCompletion, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(SelfCompletion);
    fixture.componentRef.setInput('selfModuleId', 'sm1');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const el: HTMLElement = fixture.nativeElement;
    const at = (id: string) => el.querySelector<HTMLElement>(`[data-e2e="${id}"]`)!;

    // The next read is held: it carries the state before the save and answers after it.
    let release!: () => void;
    const held = new Promise<void>((r) => (release = r));
    let first = true;
    api.getSelf = async () => {
      const old = recorded.current;
      if (!first) return old;
      first = false;
      await held;
      return open;
    };
    changes.update((n) => n + 1);
    await settle();
    at('selfcmp.yes').click();
    await settle();
    at('selfcmp.save').click();
    await settle();
    release();
    await settle();
    expect(at('selfcmp.yes').getAttribute('aria-pressed')).toBe('true');
    expect(at('selfcmp.state').textContent).toContain('Abgeschlossen');
  });

  it('keeps a comment typed while the save runs, also over the next live load', async () => {
    const changes = signal(0);
    let held = SelfModuleCompletion.fromPartial({ selfModuleId: 'sm1', canRecord: true });
    let answer: () => void = () => undefined;
    const api = {
      changes,
      getSelf: () => Promise.resolve(held),
      recordSelf: async (_id: string, status: CompletionStatus, comment: string) => {
        held = SelfModuleCompletion.fromPartial({ ...held, status, comment });
        const saved = held;
        await new Promise<void>((r) => (answer = r));
        return saved;
      },
    };
    TestBed.overrideComponent(SelfCompletion, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(SelfCompletion);
    fixture.componentRef.setInput('selfModuleId', 'sm1');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    const at = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="selfcmp.${id}"]`)!;
    const type = async (text: string) => {
      (at('comment') as HTMLTextAreaElement).value = text;
      at('comment').dispatchEvent(new Event('input'));
      await settle();
    };
    await settle();
    at('yes').click();
    await type('Gut');
    at('save').click();
    await settle();
    await type('Gut gemacht');
    answer();
    await settle();
    changes.update((n) => n + 1);
    await settle();
    expect((at('comment') as HTMLTextAreaElement).value).toBe('Gut gemacht');
    expect(at('status').textContent).toContain('noch nicht gespeichert');
    at('save').click();
    await settle();
    answer();
    await settle();
    expect(held.comment).toBe('Gut gemacht');
    expect(at('status').textContent).toContain('Gespeichert');
  });
});
