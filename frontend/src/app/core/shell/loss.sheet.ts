import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  afterNextRender,
  inject,
  input,
  viewChild,
} from '@angular/core';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { I18n, I18nKey } from '../i18n/i18n';
import type { LossQuestion } from '../session-end';

/**
 * The question before entries are lost that were made without a network (SessionEnd): how many, and whose they are when somebody else is asked.
 * Keeping them is the main button. The page below cannot be used until it is answered.
 */
@Component({
  selector: 'sk-loss-sheet',
  imports: [Button, Icon],
  template: `
    <section
      class="sk-fb-dialog sk-stepup"
      role="alertdialog"
      aria-modal="true"
      aria-labelledby="sk-loss-title"
      aria-describedby="sk-loss-text"
      data-e2e="shell.loss"
    >
      <div class="sk-badge-icon" aria-hidden="true"><sk-icon name="alert" /></div>
      <h2 class="sk-h2 sk-m0" id="sk-loss-title">
        {{ i18n.t(question().whose ? 'shell.loss.other.title' : 'shell.loss.title') }}
      </h2>
      <p class="sk-m0" id="sk-loss-text" data-e2e="shell.loss.text">{{ text() }}</p>
      <div class="sk-actions">
        <button skButton (click)="question().answer(true)" data-e2e="shell.loss.leave">
          {{ i18n.t(question().whose ? 'shell.loss.other.leave' : 'shell.loss.leave') }}
        </button>
        <button #stay skButton variant="primary" (click)="question().answer(false)" data-e2e="shell.loss.stay">
          {{ i18n.t(question().whose ? 'shell.loss.other.stay' : 'shell.loss.stay') }}
        </button>
      </div>
    </section>
  `,
  host: { class: 'sk-fb-layer', '(document:keydown.escape)': 'question().answer(false)' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class LossSheet {
  protected readonly i18n = inject(I18n);
  readonly question = input.required<LossQuestion>();
  private readonly stay = viewChild.required('stay', { read: ElementRef<HTMLButtonElement> });

  constructor() {
    const host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
    let below: HTMLElement[] = [];
    afterNextRender(() => {
      below = [...(host.parentElement?.children ?? [])].filter(
        (e): e is HTMLElement => e !== host && e instanceof HTMLElement && !e.inert,
      );
      below.forEach((e) => (e.inert = true));
      this.stay().nativeElement.focus();
    });
    inject(DestroyRef).onDestroy(() => below.forEach((e) => (e.inert = false)));
  }

  protected text(): string {
    const { entries, whose } = this.question();
    const key: I18nKey = whose
      ? entries === 1
        ? 'shell.loss.other.text.one'
        : 'shell.loss.other.text.other'
      : entries === 1
        ? 'shell.loss.text.one'
        : 'shell.loss.text.other';
    return this.i18n.t(key, { n: entries, name: whose });
  }
}
