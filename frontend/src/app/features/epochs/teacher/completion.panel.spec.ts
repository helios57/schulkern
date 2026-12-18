import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import {
  CompletionRow,
  CompletionStatus,
  GetCompletionsResponse,
} from '../../../../gen/schulkern/epochs/v1/completions';
import { I18n } from '../../../core/i18n/i18n';
import { epochsDictionary } from '../epochs.i18n';
import { CompletionApi } from './completion.api';
import { CompletionPanel } from './completion.panel';

// Slice 2F.9: a read that began before a save and answers after it must not take the saved value off the screen.

describe('the tab Abschluss: a stale read', () => {
  it('does not revert a saved status when a read that began before the save answers after it', async () => {
    const row = (status: CompletionStatus): CompletionRow =>
      CompletionRow.fromPartial({ studentId: 's1', name: 'Lara Wenger', status, enrolmentId: 'e1' });
    const respond = (status: CompletionStatus): GetCompletionsResponse =>
      GetCompletionsResponse.fromPartial({ offeringId: 'o1', canRecord: true, rows: [row(status)] });
    const server = { status: CompletionStatus.COMPLETION_STATUS_UNSPECIFIED };
    const held: { release?: () => void } = {};
    let hold = false;
    const api = {
      changes: signal(0),
      get: async () => {
        // The answer carries the state at the time of the call.
        const answer = respond(server.status);
        if (hold) {
          hold = false;
          await new Promise<void>((r) => (held.release = r));
        }
        return answer;
      },
      record: (_o: string, entries: { status: CompletionStatus }[]) => {
        server.status = entries[0].status;
        return Promise.resolve({ completions: respond(server.status), errors: [], saved: 1 });
      },
    };
    TestBed.overrideComponent(CompletionPanel, { set: { providers: [{ provide: CompletionApi, useValue: api }] } });
    const i18n = TestBed.inject(I18n);
    await i18n.use('de-CH');
    await i18n.register('epochs', epochsDictionary);
    const fixture = TestBed.createComponent(CompletionPanel);
    fixture.componentRef.setInput('offeringId', 'o1');
    const settle = async () => {
      for (let round = 0; round < 6; round++) {
        fixture.detectChanges();
        await fixture.whenStable();
        for (let tick = 0; tick < 5; tick++) await Promise.resolve();
      }
      fixture.detectChanges();
    };
    await settle();
    const select = () =>
      (fixture.nativeElement as HTMLElement).querySelector<HTMLSelectElement>('[data-e2e="cmp.select"]')!;
    expect(select().value).toBe(String(CompletionStatus.COMPLETION_STATUS_UNSPECIFIED));

    // A read starts (a live event) and is held; before it answers, the teacher chooses a status and the save finishes.
    hold = true;
    api.changes.update((n) => n + 1);
    await settle();
    select().value = String(CompletionStatus.COMPLETION_STATUS_COMPLETED);
    select().dispatchEvent(new Event('change'));
    await settle();
    expect(select().value).toBe(String(CompletionStatus.COMPLETION_STATUS_COMPLETED));
    held.release!();
    await settle();
    expect(select().value).toBe(String(CompletionStatus.COMPLETION_STATUS_COMPLETED));
  });
});
