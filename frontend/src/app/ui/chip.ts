import { Directive, input } from '@angular/core';

export type ChipTone = 'neutral' | 'primary' | 'accent' | 'ok' | 'warn' | 'danger';

/** `sk-chip`: a status as icon + word, never colour alone: `<span skChip tone="ok"><sk-icon name="check" /> Bereit</span>`. */
@Directive({
  selector: '[skChip]',
  host: {
    class: 'sk-chip',
    '[class.sk-chip--primary]': "tone() === 'primary'",
    '[class.sk-chip--accent]': "tone() === 'accent'",
    '[class.sk-chip--ok]': "tone() === 'ok'",
    '[class.sk-chip--warn]': "tone() === 'warn'",
    '[class.sk-chip--danger]': "tone() === 'danger'",
  },
})
export class Chip {
  readonly tone = input<ChipTone>('neutral');
}
