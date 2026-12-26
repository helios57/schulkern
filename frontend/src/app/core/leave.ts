import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  DestroyRef,
  ElementRef,
  Injectable,
  computed,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { I18n } from './i18n/i18n';
import { Unsaved } from './unsaved';
import { Button } from '../ui/button';
import { Icon } from '../ui/icon';

/** A form of the page with something typed that is not saved, also while they are being saved. */
export interface TypedForm {
  dirty(): boolean;
  discard(): void;
  /**
   * What is on its way to the server while nothing else is unsaved: false when it was not saved. Whoever leaves in that moment is asked only when the answer
   * does not come at once. Undefined when something waits for the person.
   */
  settles?(): Promise<boolean> | undefined;
}

/** How long a page waits for an answer that is under way before it asks: the usual save is through long before, a dead connection is not worth more. */
export const ANSWER_MS = 1000;

/**
 * The one question before typed entries are lost, for a page and the forms in it: another page, another child, the sign-out, a closed window. Provide it
 * at the page and show it with `sk-leave`. A session that has ended holds nobody.
 */
@Injectable()
export class Leave {
  private readonly unsaved = inject(Unsaved);
  private readonly forms = signal<readonly TypedForm[]>([]);
  /** The question on the screen; true leaves. */
  readonly asking = signal<((leave: boolean) => void) | undefined>(undefined);
  readonly dirty = computed(() => this.forms().some((f) => f.dirty()));

  constructor() {
    const view = inject(DOCUMENT).defaultView;
    const closing = (event: BeforeUnloadEvent) => {
      if (this.dirty() && !this.unsaved.released) event.preventDefault();
    };
    view?.addEventListener('beforeunload', closing);
    const ends = inject(DestroyRef);
    ends.onDestroy(() => view?.removeEventListener('beforeunload', closing));
    ends.onDestroy(this.unsaved.watch(() => this.mayLeave()));
  }

  /** Adds a form; returns how it goes again. */
  watch(form: TypedForm): () => void {
    this.forms.update((all) => [...all, form]);
    return () => this.forms.update((all) => all.filter((f) => f !== form));
  }

  /** Whether the page may go, or only some of its forms; asks when something typed would be lost. */
  mayLeave(only?: readonly TypedForm[]): Promise<boolean> | boolean {
    const forms = () => only ?? this.forms();
    const unsaved = () => forms().filter((f) => f.dirty());
    if (unsaved().length === 0 || this.unsaved.released) return true;
    const answers = unsaved().map((f) => f.settles?.());
    if (answers.some((a) => !a)) return this.ask(forms);
    let timer: ReturnType<typeof setTimeout> | undefined;
    const late = new Promise<boolean>((resolve) => (timer = setTimeout(() => resolve(false), ANSWER_MS)));
    return Promise.race([Promise.all(answers).then((all) => all.every(Boolean)), late]).then((saved) => {
      clearTimeout(timer);
      return (saved && unsaved().length === 0) || this.unsaved.released || this.ask(forms);
    });
  }

  private ask(forms: () => readonly TypedForm[]): Promise<boolean> {
    this.asking()?.(false);
    return new Promise<boolean>((resolve) =>
      this.asking.set((leave) => {
        this.asking.set(undefined);
        if (leave) forms().forEach((f) => f.discard());
        resolve(leave);
      }),
    );
  }
}

/** The question, at the top of the page; it takes the focus. */
@Component({
  selector: 'sk-leave',
  imports: [Button, Icon],
  template: `
    @if (leave.asking(); as answer) {
      <div class="sk-banner" role="alertdialog" aria-labelledby="sk-t-leave" data-e2e="shell.leave">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <p class="sk-m0 sk-strong" id="sk-t-leave">{{ i18n.t('shell.leave') }}</p>
          <div class="sk-actions">
            <button #stay skButton variant="primary" (click)="answer(false)" data-e2e="shell.leave.stay">
              {{ i18n.t('shell.leave.stay') }}
            </button>
            <button skButton variant="danger" (click)="answer(true)" data-e2e="shell.leave.go">
              {{ i18n.t('shell.leave.go') }}
            </button>
          </div>
        </div>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LeaveQuestion {
  protected readonly i18n = inject(I18n);
  protected readonly leave = inject(Leave);
  private readonly stay = viewChild('stay', { read: ElementRef<HTMLElement> });

  constructor() {
    effect(() => {
      const button = this.stay()?.nativeElement;
      button?.focus();
      button?.scrollIntoView({ block: 'nearest' });
    });
  }
}
