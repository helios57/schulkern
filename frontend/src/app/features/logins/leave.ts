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
import { I18n } from '../../core/i18n/i18n';
import { Unsaved } from '../../core/unsaved';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';

/** A form of the page with logins that are typed and not saved, also while they are being saved. */
export interface TypedLogins {
  dirty(): boolean;
  discard(): void;
}

/**
 * The one question before typed logins are lost, for a page and the forms in it: another page, another child, the sign-out, a closed window. Provide it
 * at the page and show it with `sk-logins-leave`. A session that has ended holds nobody.
 */
@Injectable()
export class LoginsLeave {
  private readonly unsaved = inject(Unsaved);
  private readonly forms = signal<readonly TypedLogins[]>([]);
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
  watch(form: TypedLogins): () => void {
    this.forms.update((all) => [...all, form]);
    return () => this.forms.update((all) => all.filter((f) => f !== form));
  }

  /** Whether the page or the form may go; asks when something typed would be lost. */
  mayLeave(): Promise<boolean> | boolean {
    if (!this.dirty() || this.unsaved.released) return true;
    this.asking()?.(false);
    return new Promise<boolean>((resolve) =>
      this.asking.set((leave) => {
        this.asking.set(undefined);
        if (leave) this.forms().forEach((f) => f.discard());
        resolve(leave);
      }),
    );
  }
}

/** The question, at the top of the page; it takes the focus. */
@Component({
  selector: 'sk-logins-leave',
  imports: [Button, Icon],
  template: `
    @if (leave.asking(); as answer) {
      <div class="sk-banner" role="alertdialog" aria-labelledby="lg-t-leave" data-e2e="logins.leave">
        <sk-icon name="alert" />
        <div class="sk-grow sk-min0 sk-vstack sk-vstack--tight">
          <p class="sk-m0 sk-strong" id="lg-t-leave">{{ i18n.t('logins.leave') }}</p>
          <div class="sk-actions">
            <button #stay skButton variant="primary" (click)="answer(false)" data-e2e="logins.leave.stay">
              {{ i18n.t('logins.leave.stay') }}
            </button>
            <button skButton variant="danger" (click)="answer(true)" data-e2e="logins.leave.go">
              {{ i18n.t('logins.leave.go') }}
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
  protected readonly leave = inject(LoginsLeave);
  private readonly stay = viewChild('stay', { read: ElementRef<HTMLElement> });

  constructor() {
    effect(() => {
      const button = this.stay()?.nativeElement;
      button?.focus();
      button?.scrollIntoView({ block: 'nearest' });
    });
  }
}
