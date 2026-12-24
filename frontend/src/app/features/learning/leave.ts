import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  ElementRef,
  Injectable,
  Injector,
  afterNextRender,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { CanDeactivateFn } from '@angular/router';
import { I18n } from '../../core/i18n/i18n';
import { SessionStore } from '../../core/rpc/session.store';
import { Unsaved as Typed } from '../../core/unsaved';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { LearningApi } from './learning.api';

/** Something on the page that a person typed. */
export interface Unsaved {
  /** Saves it; false when it is not saved. */
  settle(): Promise<boolean>;
  /** Something would be lost now. */
  dirty(): boolean;
  discard(): void;
  enter(): void;
}

/** What somebody typed in a field that is no longer there. */
export interface LostWords {
  readonly name: string;
  readonly text: string;
}

/** Where a text is held until it is saved. */
export interface Place {
  /** The field is no longer on the page; its last save still runs. */
  gone(): void;
  /** Nothing is left to do, but for words that could not be saved. */
  done(lost?: LostWords): void;
}

/**
 * What is typed on the pages of the year report and not saved yet. Before a page, a tab or an editor goes, `mayLeave` saves it; what cannot be
 * saved is asked for, so no words go without a word. All of it ends with the session: the next person at this screen sees none of it, and
 * nothing that still waits is sent under her name.
 */
@Injectable()
export class Leaving {
  private readonly api = inject(LearningApi);
  private readonly typed = inject(Typed);
  private readonly session = inject(SessionStore);
  private readonly open = new Set<Unsaved>();
  /** Fields that are gone and still save. */
  private readonly leftover = new Set<Unsaved>();
  private person: string | undefined;
  /** Whoever waits for an answer while the connection goes. */
  private readonly waiting = new Set<() => void>();
  /** Resolves the question on the screen: true leaves without saving. */
  readonly asking = signal<((leave: boolean) => void) | undefined>(undefined);
  /** Words whose field somebody else took away, and which could not be saved: they stay here to be copied. */
  readonly lost = signal<readonly LostWords[]>([]);

  constructor() {
    effect(() => {
      if (!this.api.connected()) untracked(() => [...this.waiting].forEach((stop) => stop()));
    });
    effect(() => {
      const person = this.session.me()?.userId;
      untracked(() => {
        if (this.person !== undefined && person !== this.person) this.end();
        this.person = person;
      });
    });
  }

  /** The person signed out, or her session has ended. */
  signedOut(): boolean {
    return this.typed.released || this.session.me() === null;
  }

  /** The shell asks too, before a sign-out and another view of the person. */
  watch(): () => void {
    return this.typed.watch(() => this.mayLeave());
  }

  /** The person signs out: nothing of what she typed stays here or is still sent. */
  end(): void {
    [...this.open, ...this.leftover].forEach((t) => t.discard());
    this.open.clear();
    this.leftover.clear();
    this.lost.set([]);
    this.close();
    this.api.end();
  }

  add(text: Unsaved): Place {
    this.open.add(text);
    return {
      gone: () => {
        if (this.open.delete(text)) this.leftover.add(text);
      },
      done: (lost) => {
        const held = this.open.delete(text) || this.leftover.delete(text);
        if (held && lost) this.lost.update((all) => [...all, lost]);
      },
    };
  }

  dirty(): boolean {
    return [...this.open].some((t) => t.dirty());
  }

  /** Takes the question off the screen; whoever asked it stays. */
  private close(): void {
    const answer = this.asking();
    this.asking.set(undefined);
    answer?.(false);
  }

  /** Saves a text, but waits for no answer without a connection: then what is not saved yet is asked for. */
  async settle(text: Unsaved): Promise<boolean> {
    if (!this.api.connected()) return !text.dirty();
    let stop: () => void = () => undefined;
    const lost = new Promise<boolean>((resolve) => {
      stop = () => resolve(!text.dirty());
      this.waiting.add(stop);
    });
    try {
      return await Promise.race([text.settle(), lost]);
    } finally {
      this.waiting.delete(stop);
    }
  }

  async mayLeave(): Promise<boolean> {
    const texts = [...this.open];
    await Promise.all(texts.map((t) => this.settle(t)));
    // Asked once all have answered: what was saved meanwhile needs no question, and what was typed meanwhile does.
    const left = texts.filter((t) => this.open.has(t) && t.dirty());
    // A second attempt takes the place of the first question, also when there is nothing to ask any more; each question clears only itself.
    this.close();
    if (left.length === 0) return true;
    let mine: ((leave: boolean) => void) | undefined;
    const leave = await new Promise<boolean>((resolve) => {
      mine = resolve;
      this.asking.set(resolve);
    });
    const last = this.asking() === mine;
    if (last) this.asking.set(undefined);
    if (leave) left.forEach((t) => t.discard());
    else if (last) left.find((t) => this.open.has(t))?.enter();
    return leave;
  }

  forget(words: LostWords): void {
    this.lost.update((all) => all.filter((x) => x !== words));
  }
}

/** Asks before a page goes, but holds nobody whose session has ended: the next person at this screen sees no report. */
export const leaveLearning: CanDeactivateFn<unknown> = (_page, _route, _state, next) => {
  const leaving = inject(Leaving);
  if (leaving.signedOut()) {
    leaving.end();
    return true;
  }
  return /^\/(login|demo)\b/.test(next.url) || leaving.mayLeave();
};

/** The question before typed words are lost; it stands at the top of the page and takes the focus. */
@Component({
  selector: 'sk-yr-leave',
  imports: [Button, Icon],
  template: `
    @if (leaving.asking(); as answer) {
      <div
        class="sk-banner sk-yr-ask"
        role="alertdialog"
        aria-labelledby="yr-t-leave"
        aria-describedby="yr-d-leave"
        data-e2e="yr.leave"
      >
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <p class="sk-m0">
            <span class="sk-strong" id="yr-t-leave">{{ i18n.t('learning.leave.title') }}</span>&ngsp;
            <span id="yr-d-leave">{{ i18n.t('learning.leave.text') }}</span>
          </p>
          <div class="sk-actions">
            <button skButton variant="primary" (click)="answer(false)" data-e2e="yr.leave.stay">
              {{ i18n.t('learning.leave.stay') }}
            </button>
            <button skButton variant="danger" (click)="answer(true)" data-e2e="yr.leave.go">
              {{ i18n.t('learning.leave.go') }}
            </button>
          </div>
        </div>
      </div>
    }
    @for (x of leaving.lost(); track x) {
      <div class="sk-banner" role="alert" data-e2e="yr.lost">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <p class="sk-m0">{{ i18n.t('learning.lost', { name: x.name }) }}</p>
          <p class="sk-yr-saved sk-pre sk-m0" data-e2e="yr.lost.text">{{ x.text }}</p>
          <button skButton class="sk-self-start" (click)="leaving.forget(x)" data-e2e="yr.lost.close">
            {{ i18n.t('learning.close') }}
          </button>
        </div>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LeaveAsk {
  protected readonly i18n = inject(I18n);
  protected readonly leaving = inject(Leaving);

  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    const injector = inject(Injector);
    // Closing the window waits for nobody: the browser asks with its own words.
    const view = inject(DOCUMENT).defaultView;
    inject(DestroyRef).onDestroy(this.leaving.watch());
    const ask = (event: BeforeUnloadEvent): void => {
      if (this.leaving.dirty() && !this.leaving.signedOut()) event.preventDefault();
    };
    view?.addEventListener('beforeunload', ask);
    inject(DestroyRef).onDestroy(() => view?.removeEventListener('beforeunload', ask));
    effect(() => {
      if (this.leaving.asking())
        afterNextRender(() => host.querySelector<HTMLElement>('[data-e2e="yr.leave.stay"]')?.focus(), { injector });
    });
  }
}
