import { ChangeDetectionStrategy, Component, inject, input } from '@angular/core';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { I18n } from '../../../core/i18n/i18n';
import { ExportsApi } from './exports.api';
import { PrintButton } from './print-button';

/** *Kontrollblatt als PDF* of an offering (boards TeacherModule and OfferingDetail; UJ-16.S26, UJ-17.S34): for every teacher, the secretary and the school admin. */
@Component({
  selector: 'sk-control-sheet',
  imports: [PrintButton],
  template: `<sk-print-button
    [label]="i18n.t('epochs.tm.control')"
    [failure]="i18n.t('epochs.tm.list.failed')"
    e2e="list.control"
    [make]="make"
  />`,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ControlSheet {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ExportsApi);
  readonly offeringId = input.required<string>();
  protected readonly make = (): Promise<ExportFile> => this.api.controlSheet(this.offeringId());
}
