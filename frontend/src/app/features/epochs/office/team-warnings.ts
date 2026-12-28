import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
import type { TeamWarning } from '../../../../gen/schulkern/epochs/v1/teamday';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';

const DAYS = ['epochs.ds.day.1', 'epochs.ds.day.2', 'epochs.ds.day.3', 'epochs.ds.day.4', 'epochs.ds.day.5'] as const;
const PARTS = ['epochs.td.warn.part.1', 'epochs.td.warn.part.2', 'epochs.td.warn.part.3'] as const;

/** A warning in one sentence: what somebody has then, or that she does not work then (REQ-CUST-GOV-102). */
export function warningText(i18n: I18n, w: TeamWarning): string {
  const name = w.name;
  if (w.away) return i18n.t('epochs.td.warn.away', { name });
  if (w.outside) {
    const weekday = i18n.t(DAYS[w.weekday - 1] ?? DAYS[0]);
    const day = /^(fr|it)/.test(i18n.locale()) ? weekday.toLowerCase() : weekday;
    const when = i18n.t(PARTS[w.part - 1] ?? PARTS[0], { day });
    return w.place
      ? i18n.t('epochs.td.warn.place', { name, when, place: w.place })
      : i18n.t('epochs.td.warn.off', { name, when });
  }
  const what = w.unnamed ? i18n.t('epochs.td.offering') : w.title;
  return what
    ? i18n.t('epochs.td.warn.busy', { name, time: w.startsAt, what })
    : i18n.t('epochs.td.warn.coaching', { name, time: w.startsAt, children: w.children.join(', ') }).trim();
}

/** Asks before something is stored that does not fit: *Trotzdem speichern* or *Abbrechen*. */
@Component({
  selector: 'sk-save-anyway',
  imports: [Button, Icon],
  template: `
    <div class="sk-ds-mark sk-vstack sk-vstack--tight" role="alert" data-e2e="td.warning">
      @for (w of warnings(); track $index) {
        <span class="sk-sm"><sk-icon name="alert" /> {{ text(w) }}</span
        >&ngsp;
      }
      <strong class="sk-sm">{{ i18n.t('epochs.td.warn.ask') }}</strong>
      <div class="sk-actions">
        <button skButton (click)="cancelled.emit()" data-e2e="td.warning.cancel">
          {{ i18n.t('epochs.coach.remove.cancel') }}
        </button>
        <button skButton variant="primary" [disabled]="busy()" (click)="confirmed.emit()" data-e2e="td.warning.anyway">
          {{ i18n.t('epochs.saveAnyway') }}
        </button>
      </div>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SaveAnyway {
  protected readonly i18n = inject(I18n);
  readonly warnings = input.required<readonly TeamWarning[]>();
  readonly busy = input(false);
  readonly confirmed = output();
  readonly cancelled = output();
  protected text(w: TeamWarning): string {
    return warningText(this.i18n, w);
  }
}

/** Somebody else saved another text since this one was begun: both are to be seen, and nothing is lost before one of them is chosen. */
@Component({
  selector: 'sk-newer-text',
  imports: [Button],
  template: `
    <div class="sk-ds-mark sk-vstack sk-vstack--tight" role="status" data-e2e="td.newer">
      <span class="sk-sm">{{ i18n.t('epochs.td.newer') }}</span>&ngsp;
      <strong class="sk-sm sk-td-text" data-e2e="td.newer.text">{{ text() || i18n.t('epochs.td.newer.none') }}</strong>
      <div class="sk-actions">
        <button type="button" skButton (click)="taken.emit()" data-e2e="td.newer.take">
          {{ i18n.t('epochs.td.newer.take') }}
        </button>
        <button type="button" skButton (click)="kept.emit()" data-e2e="td.newer.keep">
          {{ i18n.t('epochs.td.newer.keep') }}
        </button>
      </div>
    </div>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NewerText {
  protected readonly i18n = inject(I18n);
  /** What stands there now. */
  readonly text = input.required<string>();
  readonly taken = output();
  readonly kept = output();
}

/** The small sign in a cell: the sentence comes with the pointer or a tap. */
@Component({
  selector: 'sk-warning-sign',
  imports: [Icon],
  template: `
    <button
      type="button"
      class="sk-td-sign"
      [title]="text()"
      [attr.aria-label]="text()"
      [attr.aria-expanded]="open()"
      (click)="open.set(!open())"
      data-e2e="td.warn"
    >
      <sk-icon name="alert" />
    </button>
    @if (open()) {
      <span class="sk-xs" data-e2e="td.warn.text">{{ text() }}</span>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class WarningSign {
  private readonly i18n = inject(I18n);
  readonly warnings = input.required<readonly TeamWarning[]>();
  protected readonly open = signal(false);
  protected text(): string {
    return this.warnings()
      .map((w) => warningText(this.i18n, w))
      .join(' ');
  }
}
