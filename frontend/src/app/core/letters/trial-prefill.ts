import { inject, signal } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { TrialChild } from '../../../gen/schulkern/core/v1/letters';
import type { I18nKey } from '../i18n/i18n';
import { LettersApi, refused } from './letters.api';

/** The trial child a form enrols (`?trial=<id>`; slice 9B.49; UJ-19.S52), handed over once she is read; provide LettersApi at the page. */
export function injectTrial(fill: (child: TrialChild) => void): {
  /** Her record, once she is known; empty for any other child. */
  readonly id: () => string;
  /** What the form says about it. */
  readonly note: () => I18nKey | undefined;
  /** Whether saving failed because somebody else enrolled or deleted her meanwhile; the next save adds the child without the trial. */
  readonly lost: (error: unknown) => boolean;
} {
  const api = inject(LettersApi);
  const asked = inject(ActivatedRoute).snapshot.queryParamMap.get('trial') ?? '';
  const id = signal('');
  const note = signal<I18nKey | undefined>(undefined);
  const gone = (error?: unknown) => {
    console.warn('the trial child was not read', error);
    note.set('people.new.trialGone');
  };
  if (asked)
    void api.trialChildren().then((all) => {
      const child = all.children.find((c) => c.id === asked);
      if (!child) return gone();
      id.set(child.id);
      note.set('people.new.trial');
      fill(child);
    }, gone);
  const lost = (error: unknown) => {
    if (!refused(error, GrpcStatus.NOT_FOUND, 'trial_child')) return false;
    id.set('');
    note.set(undefined);
    return true;
  };
  return { id, note, lost };
}
