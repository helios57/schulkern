import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injectable,
  Injector,
  afterNextRender,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';

/** What can take the focus in a form. */
const FIELDS = ['input', 'select', 'textarea', 'button'].map((tag) => `${tag}:enabled`).join();

/**
 * The last thing done on the page, one for all notes: a note made when its form closes knows of the typing before it. The events are
 * caught before the page handles them, so both are right when a text changes.
 */
@Injectable({ providedIn: 'root' })
class LastAct {
  /** It was typing or choosing in a field, not a click or a key such as Enter. */
  typing = false;
  /** The last click on a main button (*Speichern*), a new object for each. */
  readonly pressed = signal<{ readonly button: Element } | null>(null);

  constructor() {
    const stop = new AbortController();
    const on = (type: string, act: (event: Event) => void) =>
      document.addEventListener(type, act, { capture: true, signal: stop.signal });
    on('input', () => (this.typing = true));
    on('submit', () => (this.typing = false));
    on('click', (event) => {
      this.typing = false;
      const button = event.target instanceof Element ? event.target.closest('.sk-btn--primary') : null;
      if (button) this.pressed.set({ button });
    });
    inject(DestroyRef).onDestroy(() => stop.abort());
  }
}

/**
 * What a card of the settings says after *Speichern*, where the button is (or was, when the form closed):
 * "Gespeichert um 10:04", or why nothing was saved (issue 359; REQ-CUST-GOV-024; UJ-17.S71, S100, E46). It brings
 * itself into view, because on a phone a closed form is much shorter than the open one, also when *Speichern* is refused again
 * for the same reason, but never while somebody types: a refusal that comes back with the text of a field leaves the page where it is. With `jump` the refusal is about
 * an entry further up, and *Zur Eingabe* goes there. With `stale` the form keeps what was typed and *Neuen Stand laden* asks
 * the card to open again on the new state; once it has, the focus is in the form, since the button is gone.
 *
 *   <sk-save-note okId="settings.levels.saved" badId="settings.levels.failed" [saved]="savedText()" [failed]="why()" />
 */
@Component({
  selector: 'sk-save-note',
  imports: [Button, Icon],
  template: `
    <div role="status" [attr.data-e2e]="okId()">
      @if (saved(); as text) {
        <span class="sk-save-ok"><sk-icon name="check" />{{ text }}</span>
      }
    </div>
    @if (failed(); as text) {
      <div class="sk-save-bad" role="alert" [attr.data-e2e]="badId()">
        <sk-icon name="alert" /><span>{{ text }}</span>
      </div>
      @if (jump()) {
        <button skButton variant="ghost" class="sk-self-start" (click)="toEntry()" [attr.data-e2e]="badId() + '.go'">
          {{ i18n.t('settings.toEntry') }}
        </button>
      }
      @if (stale()) {
        <button skButton class="sk-self-start" (click)="loadNew()" [attr.data-e2e]="badId() + '.reload'">
          {{ i18n.t('settings.loadNew') }}
        </button>
      }
    }
  `,
  host: { class: 'sk-save-note' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SaveNote {
  protected readonly i18n = inject(I18n);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;

  /** The test selector of the text after a save. */
  readonly okId = input.required<string>();
  /** The test selector of the refusal; *Zur Eingabe* has it with `.go`. */
  readonly badId = input.required<string>();
  /** The text after a save, else empty. */
  readonly saved = input('');
  /** Why nothing was saved, else empty. */
  readonly failed = input('');
  /** The refusal names an entry of the form above. */
  readonly jump = input(false);
  /** Somebody else saved the same thing meanwhile: *Neuen Stand laden* drops what was typed, only at that click. */
  readonly stale = input(false);
  readonly reload = output<void>();

  constructor() {
    const injector = inject(Injector);
    const last = inject(LastAct);
    let waits = false;
    const show = () => {
      if (waits) return;
      waits = true;
      afterNextRender(
        () => {
          waits = false;
          this.host.scrollIntoView?.({ block: 'nearest' });
        },
        { injector },
      );
    };
    effect(() => {
      if (!this.saved() && !this.failed()) {
        if (this.loading) afterNextRender(() => this.toForm(), { injector });
        this.loading = false;
        return;
      }
      if (!last.typing) show();
    });
    // The same refusal again changes no text: the click on the main button of the card brings the note back.
    effect(() => {
      const press = last.pressed();
      if (press && untracked(this.failed) && this.host.closest('.sk-card')?.contains(press.button)) show();
    });
  }

  /** *Neuen Stand laden* was clicked and the refusal still stands. */
  private loading = false;

  protected loadNew(): void {
    this.loading = true;
    this.reload.emit();
  }

  /**
   * The first field of the form on the new state: into the middle of the screen, with the focus. Only when the focus went with
   * the button: whoever is somewhere else already stays there.
   */
  private toForm(): void {
    const at = document.activeElement;
    if (at && at !== document.body) return;
    const card = this.host.closest('.sk-card') ?? this.host.closest('.sk-cols')?.querySelector('.sk-card');
    const form = this.host.closest('form') ?? card?.querySelector('form') ?? card;
    const field = form?.querySelector<HTMLElement>(FIELDS);
    field?.scrollIntoView?.({ block: 'center' });
    field?.focus({ preventScroll: true });
  }

  /** The first refused entry of the card: into the middle of the screen, with the focus in its field. */
  protected toEntry(): void {
    const card = this.host.closest('.sk-card');
    const field = card?.querySelector<HTMLElement>('[aria-invalid="true"]');
    const entry = field ?? [...(card?.querySelectorAll<HTMLElement>('.sk-error') ?? [])][0];
    entry?.scrollIntoView?.({ block: 'center' });
    field?.focus({ preventScroll: true });
  }
}
