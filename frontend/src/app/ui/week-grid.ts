import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** A block of the week grid: a time window or a fixed block of one weekday column (0-based). */
export interface WeekBlock {
  column: number;
  /** Minutes since midnight. */
  start: number;
  end: number;
  /** The text of a fixed block; empty for a window, which shows its times. */
  label: string;
  /** neutral: another day; selected: the day being edited; added: not saved yet; fixed: a fixed block. */
  tone: 'neutral' | 'selected' | 'added' | 'fixed';
}

/** Pixels per minute of the preview. */
const PX = 0.8;

const time = (m: number) => `${String(Math.floor(m / 60)).padStart(2, '0')}:${String(m % 60).padStart(2, '0')}`;

/**
 * The week grid in its preview variant (slice 1B.2, board TimeWindows): weekdays × time, each block at
 * its time. Positions are set through the CSSOM ([style.*]), so the strict CSP holds. The grid is one
 * image for assistive technology; `label` describes it in words.
 */
@Component({
  selector: 'sk-week-grid',
  template: `
    <div class="sk-wg" role="img" [attr.aria-label]="label()">
      <div class="sk-wg-head" aria-hidden="true">
        <span></span>
        @for (d of days(); track $index) {
          <span class="sk-xs sk-strong" [class.sk-wg-today]="$index === selected()">{{ d }}</span>
        }
      </div>
      <div class="sk-wg-body" [style.height.px]="height()" aria-hidden="true">
        @for (h of hours(); track h.label) {
          <span class="sk-wg-hour sk-xs sk-muted sk-num" [style.top.px]="h.top">{{ h.label }}</span>
          <span class="sk-wg-line" [style.top.px]="h.top"></span>
        }
        <div class="sk-wg-cols">
          @for (d of days(); track $index; let c = $index) {
            <div class="sk-wg-col">
              @for (b of placed()[c]; track $index) {
                <span
                  class="sk-slot sk-wg-block sk-xs"
                  [class.sk-slot--study]="b.tone === 'neutral'"
                  [class.sk-slot--pending]="b.tone === 'added'"
                  [class.sk-wg-fixed]="b.tone === 'fixed'"
                  [style.top.px]="b.top"
                  [style.height.px]="b.height"
                  data-e2e="ui.weekgrid.block"
                >
                  @if (b.label) {
                    <span class="sk-strong">{{ b.label }}</span>
                  } @else {
                    <span class="sk-num">{{ b.from }}</span>
                    @if (b.tall) {
                      <span class="sk-num">{{ b.to }}</span>
                    }
                  }
                </span>
              }
            </div>
          }
        </div>
      </div>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WeekGrid {
  /** The short names of the columns (Mo … Fr). */
  readonly days = input.required<readonly string[]>();
  readonly blocks = input.required<readonly WeekBlock[]>();
  /** The column being edited (highlighted). */
  readonly selected = input(-1);
  /** The grid in words. */
  readonly label = input.required<string>();

  private readonly range = computed(() => {
    const bs = this.blocks();
    const from = bs.length ? Math.floor(Math.min(...bs.map((b) => b.start)) / 60) : 8;
    const to = bs.length ? Math.ceil(Math.max(...bs.map((b) => b.end)) / 60) : 16;
    return { from, to: Math.max(to, from + 1) };
  });
  protected readonly height = computed(() => Math.round((this.range().to - this.range().from) * 60 * PX) + 8);
  protected readonly hours = computed(() => {
    const { from, to } = this.range();
    const out: { label: string; top: number }[] = [];
    for (let h = from; h <= to; h++) out.push({ label: time(h * 60), top: Math.round((h - from) * 60 * PX) });
    return out;
  });
  protected readonly placed = computed(() => {
    const from = this.range().from * 60;
    return this.days().map((_, c) =>
      this.blocks()
        .filter((b) => b.column === c)
        .map((b) => {
          const height = Math.max(16, Math.round((b.end - b.start) * PX) - 2);
          return {
            ...b,
            top: Math.round((b.start - from) * PX),
            height,
            tall: height >= 32,
            from: time(b.start),
            to: time(b.end),
          };
        }),
    );
  });
}
