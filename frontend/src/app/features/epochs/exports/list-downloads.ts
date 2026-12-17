import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { ExportFile, ExportFormat } from '../../../../gen/schulkern/epochs/v1/exports';
import { I18n } from '../../../core/i18n/i18n';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { ExportsApi } from './exports.api';
import { saveFile } from './save-file';

/**
 * *Liste als CSV* and *Liste als PDF* of an offering (boards TeacherModule and OfferingDetail; slice 2E.1, UJ-16.S9, S10,
 * UJ-17.S34): the participants as a file from the server, for every teacher, the secretary and the school admin.
 */
@Component({
  selector: 'sk-list-downloads',
  host: { class: 'sk-ld' },
  imports: [Button, Icon],
  template: `
    <div class="sk-actions" role="group" [attr.aria-label]="i18n.t('epochs.tm.list.group')">
      <button skButton [disabled]="busy()" (click)="download(formats.EXPORT_FORMAT_CSV)" data-e2e="list.csv">
        <sk-icon name="download" />{{ i18n.t('epochs.tm.csv') }}
      </button>
      <button skButton [disabled]="busy()" (click)="download(formats.EXPORT_FORMAT_PDF)" data-e2e="list.pdf">
        <sk-icon name="download" />{{ i18n.t('epochs.tm.pdf') }}
      </button>
      <button skButton [disabled]="busy()" (click)="control()" data-e2e="list.control">
        <sk-icon name="download" />{{ i18n.t('epochs.tm.control') }}
      </button>
    </div>
    @if (failed()) {
      <p class="sk-error" role="alert" data-e2e="list.failed">
        <sk-icon name="alert" />{{ i18n.t('epochs.tm.list.failed') }}
      </p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ListDownloads {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(ExportsApi);
  private readonly document = inject(DOCUMENT);
  protected readonly formats = ExportFormat;

  readonly offeringId = input.required<string>();
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);

  protected download(format: ExportFormat): Promise<void> {
    return this.save(() => this.api.participants(this.offeringId(), format));
  }

  /** *Kontrollblatt als PDF*: the sheet to fill in by hand (slice 2E.5; UJ-16.S26). */
  protected control(): Promise<void> {
    return this.save(() => this.api.controlSheet(this.offeringId()));
  }

  private async save(make: () => Promise<ExportFile>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      saveFile(this.document, await make());
    } catch {
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
