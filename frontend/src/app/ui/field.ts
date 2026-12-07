import { ChangeDetectionStrategy, Component, Directive, computed, inject, input } from '@angular/core';

let nextId = 0;

/**
 * A labelled form field with an optional help text and error:
 *
 *   <sk-field label="E-Mail" help="Wir senden einen Link." [error]="error()">
 *     <input skInput type="email" />
 *   </sk-field>
 *
 * The label, the help text and the error are tied to the control (for, aria-describedby, aria-invalid).
 */
@Component({
  selector: 'sk-field',
  template: `
    <label class="sk-label" [attr.for]="controlId">{{ label() }}</label>
    <ng-content />
    @if (help(); as text) {
      <span class="sk-help" [id]="helpId">{{ text }}</span>
    }
    @if (error(); as text) {
      <span class="sk-error" [id]="errorId" role="alert">{{ text }}</span>
    }
  `,
  host: { class: 'sk-field' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class Field {
  readonly label = input.required<string>();
  readonly help = input<string>();
  readonly error = input<string>();

  private readonly id = `sk-field-${nextId++}`;
  readonly controlId = `${this.id}-control`;
  readonly helpId = `${this.id}-help`;
  readonly errorId = `${this.id}-error`;

  /** The ids of the texts that describe the control, in reading order. */
  readonly describedBy = computed(
    () => [this.error() ? this.errorId : null, this.help() ? this.helpId : null].filter(Boolean).join(' ') || null,
  );
}

/** `sk-input` on the control inside an `sk-field`. */
@Directive({
  selector: 'input[skInput], select[skInput], textarea[skInput]',
  host: {
    class: 'sk-input',
    '[attr.id]': 'field.controlId',
    '[attr.aria-describedby]': 'field.describedBy()',
    '[attr.aria-invalid]': "field.error() ? 'true' : null",
  },
})
export class Input {
  protected readonly field = inject(Field);
}
