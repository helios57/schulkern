import { ChangeDetectionStrategy, Component, computed, inject, input, signal } from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { Address } from '../../../gen/schulkern/core/v1/people';
import type { TrialChild } from '../../../gen/schulkern/core/v1/letters';
import { Button } from '../../ui/button';
import { I18n, type I18nKey } from '../i18n/i18n';
import { numericDate } from '../people/labels';
import { LettersApi, refused } from './letters.api';

type State = 'none' | 'loading' | 'unread' | 'gone' | 'taken';

const NOTES: Readonly<Record<State, I18nKey | undefined>> = {
  none: undefined,
  loading: 'people.new.trialLoading',
  unread: 'people.new.trialUnread',
  gone: 'people.new.trialGone',
  taken: 'people.new.trial',
};

/** An address in one line, the country only of another one; empty for none. */
export function addressLine(a: Address | undefined): string {
  if (!a) return '';
  const parts = [
    `${a.street} ${a.buildingNumber}`,
    `${a.postalCode} ${a.town}`,
    a.countryCode === 'CH' ? '' : a.countryCode,
  ];
  return parts
    .map((p) => p.trim())
    .filter(Boolean)
    .join(', ');
}

/** A name as two people write it: capital letters, accents and spaces make no difference. */
const plain = (name: string) =>
  name
    .normalize('NFD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[\s-]+/g, ' ')
    .trim();

/**
 * The trial child a form enrols (slice 9B.49; UJ-19.S52): the one of the address (`?trial=<id>`), or one with the name that is typed, whom the office takes over.
 * fill gets her once she is known. Provide LettersApi at the page.
 */
export function injectTrial(fill: (child: TrialChild) => void) {
  const api = inject(LettersApi);
  const asked = inject(ActivatedRoute).snapshot.queryParamMap.get('trial') ?? '';
  const state = signal<State>(asked ? 'loading' : 'none');
  const child = signal<TrialChild | undefined>(undefined);
  const open = signal<readonly TrialChild[]>([]);
  const take = (c: TrialChild) => {
    child.set(c);
    state.set('taken');
    fill(c);
  };
  const load = async (): Promise<void> => {
    const wanted = state() !== 'none';
    if (wanted) state.set('loading');
    try {
      open.set((await api.trialChildren()).children);
    } catch (error) {
      console.warn('the trial children were not read', error);
      if (wanted) state.set('unread');
      return;
    }
    if (!wanted) return;
    const found = open().find((c) => c.id === asked);
    if (found) take(found);
    else state.set('gone');
  };
  void load();
  return {
    /** Her record, once she is known; empty for any other child. */
    id: computed(() => child()?.id ?? ''),
    /** The address that was given with the trial, in words. */
    address: computed(() => addressLine(child()?.address)),
    /** What the form says about it. */
    note: computed(() => NOTES[state()]),
    /** The form waits: whether she is that child is not known yet, and saving would lose the link. */
    waits: computed(() => state() === 'loading' || state() === 'unread'),
    unread: computed(() => state() === 'unread'),
    retry: load,
    take,
    /** The open trial children with this name, while the form enrols none. */
    named: (first: string, last: string): readonly TrialChild[] =>
      child() || !plain(first) || !plain(last)
        ? []
        : open().filter((c) => plain(c.firstName) === plain(first) && plain(c.lastName) === plain(last)),
    /** Whether saving failed because somebody else enrolled or deleted her meanwhile; the next save adds the child without the trial. */
    lost: (error: unknown): boolean => {
      const gone = refused(error, GrpcStatus.NOT_FOUND, 'trial_child');
      if (gone) {
        open.update((all) => all.filter((c) => c.id !== child()?.id));
        child.set(undefined);
        state.set('none');
      }
      return gone;
    },
  };
}

/** What a form that enrols a child says about her trial: who she is, that it is not known yet, and an open trial child with the name that is typed. */
@Component({
  selector: 'sk-trial-note',
  imports: [Button],
  template: `
    @if (trial().note(); as key) {
      <p class="sk-m0 sk-sm" role="status" data-e2e="trial.note">{{ i18n.t(key) }}</p>
    }
    @if (trial().unread()) {
      <button skButton type="button" (click)="trial().retry()" data-e2e="trial.retry">
        {{ i18n.t('people.new.trialRetry') }}
      </button>
    }
    @for (c of trial().named(first(), last()); track c.id) {
      <div class="sk-row sk-row--info" role="status" data-e2e="trial.named">
        <span class="sk-grow">{{
          i18n.t('people.new.trialNamed', { name: name(c), day: numericDate(c.firstDay) })
        }}</span>
        <button skButton type="button" (click)="trial().take(c)" data-e2e="trial.take">
          {{ i18n.t('people.new.trialTake') }}
        </button>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class TrialNote {
  protected readonly i18n = inject(I18n);
  protected readonly numericDate = numericDate;
  readonly trial = input.required<ReturnType<typeof injectTrial>>();
  readonly first = input('');
  readonly last = input('');

  protected name(c: TrialChild): string {
    return `${c.firstName} ${c.lastName}`;
  }
}
