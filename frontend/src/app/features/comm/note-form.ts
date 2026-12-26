import { ChangeDetectionStrategy, Component, OnInit, inject, input, output } from '@angular/core';
import type { ConferenceNote, ConferenceNoteKind } from '../../../gen/schulkern/comm/v1/conference_notes';
import { I18n } from '../../core/i18n/i18n';
import { value } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Field, Input } from '../../ui/field';
import { MeanwhileNote } from './meanwhile';
import { EntryId, NotesApi } from './notes.api';
import { LONGEST, TypedNote } from './typed-note';

/** The form of one note of a conference, or of an addition (board ConferenceNotes; REQ-CUST-COMM-028; UJ-04.S95, S96). */
@Component({
  selector: 'sk-note-form',
  imports: [Button, Field, Input, MeanwhileNote],
  template: `
    <form class="sk-vstack" (submit)="save($event)" [inert]="note.busy()" data-e2e="notes.form">
      <sk-field [label]="label()">
        <textarea
          skInput
          rows="5"
          [attr.maxlength]="longest"
          [value]="note.text()"
          (input)="note.text.set(value($event))"
          data-e2e="notes.text"
        ></textarea>
      </sk-field>
      <sk-meanwhile [note]="note" />
      <div class="sk-actions">
        <button
          skButton
          variant="primary"
          type="submit"
          [disabled]="note.busy() || !!note.meanwhile()"
          data-e2e="notes.save"
        >
          {{ i18n.t('rounds.notes.save') }}
        </button>
        <button skButton [disabled]="note.busy()" (click)="closed.emit()" data-e2e="notes.cancel">
          {{ i18n.t('rounds.notes.cancel') }}
        </button>
      </div>
    </form>
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class NoteForm implements OnInit {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(NotesApi);
  protected readonly value = value;
  protected readonly longest = LONGEST;
  readonly label = input.required<string>();
  readonly entry = input.required<EntryId>();
  readonly kind = input.required<ConferenceNoteKind>();
  readonly stored = input<ConferenceNote>();
  readonly reload = input.required<() => Promise<void>>();
  readonly closed = output<void>();
  protected readonly note = new TypedNote(
    () => this.stored(),
    () => this.reload()(),
  );

  ngOnInit(): void {
    this.note.start();
  }

  protected async save(event: Event): Promise<void> {
    event.preventDefault();
    if (await this.note.save((text, version) => this.api.save(this.entry(), this.kind(), text, version)))
      this.closed.emit();
  }
}
