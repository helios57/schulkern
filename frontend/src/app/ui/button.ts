import { Directive, booleanAttribute, input } from '@angular/core';

export type ButtonVariant = 'default' | 'primary' | 'soft' | 'ghost' | 'danger';

/** `sk-btn` on a button or link: `<button skButton variant="primary">`. One primary action per screen. */
@Directive({
  selector: 'button[skButton], a[skButton]',
  host: {
    class: 'sk-btn',
    '[class.sk-btn--primary]': "variant() === 'primary'",
    '[class.sk-btn--soft]': "variant() === 'soft'",
    '[class.sk-btn--ghost]': "variant() === 'ghost'",
    '[class.sk-btn--danger]': "variant() === 'danger'",
    '[class.sk-btn--block]': 'block()',
    '[attr.type]': 'type()',
  },
})
export class Button {
  readonly variant = input<ButtonVariant>('default');
  /** Full width. */
  readonly block = input(false, { transform: booleanAttribute });
  /** Buttons never submit a form by accident: the default is "button". */
  readonly type = input<'button' | 'submit' | null>('button');
}
