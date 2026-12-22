import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  effect,
  inject,
  input,
  output,
} from '@angular/core';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';

/**
 * What a card of the settings says after *Speichern*, where the button is (or was, when the form closed):
 * "Gespeichert um 10:04", or why nothing was saved (issue 359; REQ-CUST-GOV-024; UJ-17.S71, S100, E46). It brings
 * itself into view, because on a phone a closed form is much shorter than the open one, but never while somebody types: a
 * refusal that comes back with the text of a field leaves the page where it is. With `jump` the refusal is about
 * an entry further up, and *Zur Eingabe* goes there. With `stale` the form keeps what was typed and *Neuen Stand laden* asks
 * the card to open again on the new state.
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
        <button skButton class="sk-self-start" (click)="reload.emit()" [attr.data-e2e]="badId() + '.reload'">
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
    // Whether the last thing done on the page was typing or choosing in a field, or a click or a key such as Enter. Caught before
    // the page handles it, so the flag is right when the text changes.
    let typing = false;
    const stop = new AbortController();
    const on = (type: string, now: boolean) =>
      document.addEventListener(type, () => (typing = now), { capture: true, signal: stop.signal });
    on('input', true);
    on('click', false);
    on('submit', false);
    inject(DestroyRef).onDestroy(() => stop.abort());
    effect(() => {
      if ((!this.saved() && !this.failed()) || typing) return;
      afterNextRender(() => this.host.scrollIntoView?.({ block: 'nearest' }), { injector });
    });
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
