import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { map } from 'rxjs';
import { BackLink } from '../../core/back-link';
import { I18n } from '../../core/i18n/i18n';
import { Leave, LeaveQuestion } from '../../core/leave';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { ConferenceNotes } from './conference-notes';

/** *Notizen* of one child for whoever comes from a conference, the care too, who has no page of the child (board ConferenceNotes; UJ-04.S95). */
@Component({
  selector: 'sk-conference-notes-page',
  imports: [BackLink, Button, ConferenceNotes, Icon, LeaveQuestion, RouterLink],
  providers: [Leave],
  template: `
    <header class="sk-pagehead">
      <div class="sk-vstack sk-vstack--tight">
        <a
          sk-back
          skButton
          variant="ghost"
          class="sk-btn--flush sk-self-start"
          routerLink="/post/conferences"
          data-e2e="notes.back"
          >{{ i18n.t('comm.conferences') }}</a
        >
        <h1 class="sk-h1 sk-m0" data-e2e="notes.child">{{ name() || i18n.t('rounds.past') }}</h1>
      </div>
    </header>
    <sk-leave />
    @if (name() === '') {
      <p class="sk-error" role="alert" data-e2e="notes.denied">
        <sk-icon name="alert" />{{ i18n.t('rounds.notes.denied') }}
      </p>
    }
    <sk-conference-notes class="sk-cm-wide sk-block" [studentId]="id()" (child)="name.set($event)" />
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ConferenceNotesPage {
  protected readonly i18n = inject(I18n);
  private readonly leave = inject(Leave);
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  /** The child's name; undefined until the first answer, empty when the reader has nothing here. */
  protected readonly name = signal<string | undefined>(undefined);

  mayLeave(): Promise<boolean> | boolean {
    return this.leave.mayLeave();
  }
}
