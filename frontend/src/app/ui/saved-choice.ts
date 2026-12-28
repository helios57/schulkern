import { Directive, ElementRef, afterRenderEffect, inject, input, signal } from '@angular/core';

/**
 * A box or a select that saves at once: `<input type="checkbox" [skSaved]="held" #box="skSaved" (change)="box.until(save($event))">`, in place of
 * `[checked]` and `[selected]`. It shows `skSaved`, what the page holds from the server, except while a choice is being saved: then the last choice
 * stays, whatever is answered to an earlier one, and a click never means the opposite of what the person saw. Once nothing is on its way it shows
 * what is held again, also after a choice that was refused. The saves themselves must run one after the other (`Held.act`, `Turns`).
 */
@Directive({ selector: 'input[type=checkbox][skSaved], select[skSaved]', exportAs: 'skSaved' })
export class SavedChoice {
  readonly skSaved = input.required<boolean | string | number>();
  private readonly control = inject<ElementRef<HTMLInputElement | HTMLSelectElement>>(ElementRef).nativeElement;
  private readonly saving = signal(0);

  constructor() {
    // After the render: the options of a select are there, and what is held is what the answer brought.
    afterRenderEffect({
      write: () => {
        const held = this.skSaved();
        if (this.saving() > 0) return;
        if (this.control instanceof HTMLSelectElement) this.control.value = String(held);
        else this.control.checked = held === true;
      },
    });
  }

  /** The choice just made stays on the screen until `saved` has ended; whoever saves says why one was refused. */
  until(saved: Promise<unknown>): void {
    this.saving.update((n) => n + 1);
    const end = () => this.saving.update((n) => n - 1);
    saved.then(end, end);
  }
}
