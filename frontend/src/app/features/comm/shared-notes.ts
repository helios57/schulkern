import { ChangeDetectionStrategy, Component, effect, inject, signal, untracked } from '@angular/core';
import type { SharedConference } from '../../../gen/schulkern/comm/v1/conference_notes';
import { I18n } from '../../core/i18n/i18n';
import { onConnection } from '../../core/lazy-card';
import { entryTitle, writtenBy } from './note-labels';
import { NotesApi } from './notes.api';

/** What the school shared about the conferences and talks, for the parents (board Conferences, states *Elternteil*; REQ-CUST-COMM-028; UJ-04.S96). */
@Component({
  selector: 'sk-shared-notes',
  providers: [NotesApi],
  template: `
    @if (list().length > 0) {
      <section class="sk-card sk-vstack sk-cm-wide" aria-labelledby="cf-notes" data-e2e="conferences.notes">
        <h2 class="sk-h3 sk-m0" id="cf-notes">{{ i18n.t('rounds.family.notes') }}</h2>
        @for (c of list(); track $index) {
          <article class="sk-row sk-min0" [attr.aria-label]="title(c)" data-e2e="conferences.notes.entry">
            <div class="sk-grow sk-min0 sk-vstack">
              <div>
                <span class="sk-strong sk-block sk-num">{{ title(c) }}</span>
                <span class="sk-sm sk-muted">{{ i18n.t('rounds.past.with', { names: c.team.join(', ') }) }}</span>
              </div>
              @for (n of c.notes; track n.noteId) {
                <div data-e2e="conferences.notes.note">
                  @if (n.unreadable) {
                    <span class="sk-error">{{ i18n.t('rounds.notes.unreadable') }}</span>
                  } @else {
                    <span class="sk-pre sk-block" data-e2e="conferences.notes.text">{{ n.text }}</span>
                  }
                  <span class="sk-xs sk-muted sk-num">{{ by(n) }}</span>
                </div>
              }
            </div>
          </article>
        }
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SharedNotes {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(NotesApi);
  protected readonly list = signal<readonly SharedConference[]>([]);
  protected readonly by = writtenBy;
  private loads = 0;

  constructor() {
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
    onConnection(() => void this.load());
  }

  private async load(): Promise<void> {
    const call = ++this.loads;
    try {
      const list = await this.api.shared();
      if (call === this.loads) this.list.set(list);
    } catch (error) {
      console.warn('the shared notes did not load', error);
    }
  }

  protected title(c: SharedConference): string {
    return `${c.studentName} · ${entryTitle(this.i18n, c)}`;
  }
}
