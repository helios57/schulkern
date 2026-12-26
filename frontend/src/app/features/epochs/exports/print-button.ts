import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, inject, input, signal } from '@angular/core';
import { ExportFile } from '../../../../gen/schulkern/epochs/v1/exports';
import { Button } from '../../../ui/button';
import { Icon } from '../../../ui/icon';
import { saveFile } from './save-file';

/**
 * A button that has the server write a PDF and hands it to the browser's download (slice 2E.5; REQ-CUST-ACAD-023): *Kontrollblatt
 * als PDF*, *Epochenplan als PDF*, *Wochenübersicht als PDF*, *Katalog als PDF*. Nothing is kept on the screen: the file is saved and the
 * button is ready again; a failure is said in words under the button.
 */
@Component({
  selector: 'sk-print-button',
  host: { class: 'sk-print' },
  imports: [Button, Icon],
  template: `
    <button skButton [disabled]="busy() || off()" (click)="download()" [attr.data-e2e]="e2e()">
      <sk-icon name="download" />{{ label() }}
    </button>
    @if (failed()) {
      <p class="sk-error" role="alert" [attr.data-e2e]="e2e() + '.failed'"><sk-icon name="alert" />{{ failure() }}</p>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class PrintButton {
  private readonly document = inject(DOCUMENT);

  /** The text of the button. */
  readonly label = input.required<string>();
  /** The text under the button when the file could not be made. */
  readonly failure = input.required<string>();
  /** The `data-e2e` of the button. */
  readonly e2e = input.required<string>();
  /** There is nothing to print, for example because a search finds nobody. */
  readonly off = input(false);
  /** Asks the server for the file. */
  readonly make = input.required<() => Promise<ExportFile>>();
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);

  protected async download(): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.failed.set(false);
    try {
      saveFile(this.document, await this.make()());
    } catch {
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
