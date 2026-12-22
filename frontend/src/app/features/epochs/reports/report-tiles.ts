import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { TargetStanding } from '../../../../gen/schulkern/epochs/v1/reports';
import { I18n } from '../../../core/i18n/i18n';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import type { Tile } from './report';

/** The figure tiles of a report (board Reports): a value with its unit, where it stands against the target, and a line of text. */
@Component({
  selector: 'sk-report-tiles',
  imports: [Chip, Icon],
  template: `
    <ul class="sk-rp-tiles" [attr.aria-label]="i18n.t('reports.tiles')" data-e2e="rp.tiles">
      @for (t of tiles(); track t.key) {
        <li class="sk-card sk-stat" [attr.data-e2e]="'rp.tile.' + t.key">
          <div class="sk-over">{{ t.label }}</div>
          <div class="sk-num sk-cp-ws">
            <span class="sk-stat-value" data-e2e="rp.tile.value">{{ t.value }}</span>
            <span class="sk-sm sk-muted" data-e2e="rp.tile.unit">{{ t.unit }}</span>
          </div>
          @if (t.standing === reached) {
            <span skChip tone="ok" class="sk-rp-chip" data-e2e="rp.tile.standing"
              ><sk-icon name="check" />{{ i18n.t('reports.standing.reached') }}</span
            >
          } @else if (t.standing === under) {
            <span skChip tone="warn" class="sk-rp-chip" data-e2e="rp.tile.standing"
              ><sk-icon name="down" />{{ i18n.t('reports.standing.under') }}</span
            >
          } @else if (t.standing === judging) {
            <span skChip class="sk-rp-chip" data-e2e="rp.tile.standing"
              ><sk-icon name="clock" />{{ i18n.t('reports.standing.open') }}</span
            >
          }
          <div class="sk-xs sk-muted sk-num" data-e2e="rp.tile.text">{{ t.text }}</div>
        </li>
      }
    </ul>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ReportTiles {
  protected readonly i18n = inject(I18n);
  readonly tiles = input.required<readonly Tile[]>();
  protected readonly under = TargetStanding.TARGET_STANDING_UNDER;
  protected readonly reached = TargetStanding.TARGET_STANDING_REACHED;
  protected readonly judging = TargetStanding.TARGET_STANDING_OPEN;
}
