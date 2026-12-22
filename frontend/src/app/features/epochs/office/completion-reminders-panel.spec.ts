import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { GrpcError, GrpcStatus } from 'nggorpc';
import { describe, expect, it, vi } from 'vitest';
import { CompletionReminders } from '../../../../gen/schulkern/epochs/v1/evaluation';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { EvaluationApi } from '../evaluation/evaluation.api';
import { CompletionRemindersPanel } from './completion-reminders-panel';

// *Erinnerungen an offene Abschlüsse* that two people change at once (slice 2F.10): the older form keeps what is typed and sees what holds.

describe('the form of the reminders', () => {
  it('is refused over a newer state, shows it and replaces it with the next save', async () => {
    let held: CompletionReminders = { count: 3, firstDays: 7, secondDays: 14, thirdDays: 7, rowVersion: 0n };
    const api = {
      changes: signal(0),
      reminders: () => Promise.resolve(held),
      saveReminders: (_: string, r: CompletionReminders) => {
        if (r.rowVersion !== held.rowVersion) return Promise.reject(new GrpcError(GrpcStatus.ABORTED, 'stale'));
        held = { ...r, rowVersion: r.rowVersion + 1n };
        return Promise.resolve({ reminders: held, savedAt: undefined });
      },
    };
    TestBed.overrideComponent(CompletionRemindersPanel, {
      set: { providers: [{ provide: EvaluationApi, useValue: api }] },
    });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    // The texts are there: the panel does not load them a second time.
    vi.spyOn(i18n, 'register').mockResolvedValue();
    const fixture = TestBed.createComponent(CompletionRemindersPanel);
    const at = (id: string) =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLElement>(`[data-e2e="settings.reminders.${id}"]`);
    const settle = async () => {
      for (let round = 0; round < 8; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    at('edit')!.click();
    await settle();
    const first = at('days.1') as HTMLInputElement;
    first.value = '9';
    first.dispatchEvent(new Event('input'));
    // Somebody else saves one reminder after 5 days; the open form reloads what holds and keeps what is typed.
    held = { ...held, count: 1, firstDays: 5, rowVersion: 1n };
    api.changes.set(1);
    await settle();
    at('save')!.click();
    await settle();
    expect(held.firstDays).toBe(5);
    expect(at('failed')!.textContent).toContain('Inzwischen hat jemand anders');
    expect(at('now')!.textContent).toContain('5 Tage nach der Abschlusswoche');
    expect((at('days.1') as HTMLInputElement).value).toBe('9');
    at('save')!.click();
    await settle();
    expect(held).toMatchObject({ count: 3, firstDays: 9, rowVersion: 2n });
    expect(at('form')).toBeNull();
  });
});
