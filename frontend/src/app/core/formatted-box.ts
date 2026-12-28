import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import type { FormattedText, TextRun } from '../../gen/schulkern/common/v1/types';

/**
 * A text of the school with its title, paragraphs, lists and bold words in a frame (REQ-CUST-ACAD-102; UJ-02.S127): the server has taken it apart, so nothing in
 * it can be markup.
 */
@Component({
  selector: 'sk-formatted-box',
  template: `
    @if (text().title) {
      <p class="sk-strong sk-m0" data-e2e="box.title">{{ text().title }}</p>
    }
    @for (g of groups(); track $index) {
      @if (g.bullet) {
        <ul class="sk-m0">
          @for (runs of g.lines; track $index) {
            <li>
              @for (r of runs; track $index) {
                <span [class.sk-strong]="r.bold">{{ r.text }}</span>
              }
            </li>
          }
        </ul>
      } @else {
        @for (runs of g.lines; track $index) {
          <p class="sk-m0">
            @for (r of runs; track $index) {
              <span [class.sk-strong]="r.bold">{{ r.text }}</span>
            }
          </p>
        }
      }
    }
  `,
  host: { class: 'sk-card sk-vstack sk-vstack--tight sk-sm sk-wrap-anywhere', 'data-e2e': 'box' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class FormattedBox {
  readonly text = input.required<FormattedText>();
  /** Neighbouring points are one list. */
  protected readonly groups = computed(() => {
    const out: { bullet: boolean; lines: TextRun[][] }[] = [];
    for (const b of this.text().blocks) {
      const last = out.at(-1);
      if (last && last.bullet === b.bullet) last.lines.push(b.runs);
      else out.push({ bullet: b.bullet, lines: [b.runs] });
    }
    return out;
  });
}
