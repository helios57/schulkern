import { Directive } from '@angular/core';

/** `sk-card` on a block element: `<section skCard>`. */
@Directive({ selector: '[skCard]', host: { class: 'sk-card' } })
export class Card {}
