import { ChangeDetectionStrategy, Component, computed, effect, inject, input, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import type { PersonDocuments } from '../../../gen/schulkern/core/v1/documents';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { I18n } from '../i18n/i18n';
import { cardTexts } from '../lazy-card';
import { DocumentsApi, refused } from './documents.api';
import { documentsDictionary } from './documents.i18n';
import { statusLook } from './status';

/** *Dokumente* on the page of a child or of a member of the team (board PersonDetail; slices 9B.47, 9B.48; UJ-17.S201, S204): each kind the reader may see with its status, and the way to the files. For
 * anybody else there is no card. Live. */
@Component({
  selector: 'sk-documents-card',
  imports: [Chip, Icon, RouterLink],
  providers: [DocumentsApi],
  template: `
    @if (ready() && rows().length > 0) {
      <section class="sk-card sk-vstack" aria-labelledby="doc-card" data-e2e="documentsCard">
        <h2 class="sk-h3 sk-m0" id="doc-card">{{ i18n.t('documents.title') }}</h2>
        @for (r of rows(); track r.id) {
          <div class="sk-cluster" data-e2e="documentsCard.kind">
            <span class="sk-grow sk-min0 sk-wrap-anywhere">{{ r.name }}</span>
            <span skChip [tone]="r.look.tone"><sk-icon [name]="r.look.icon" />{{ i18n.t(r.look.key) }}</span>
          </div>
        }
        <a
          class="sk-row"
          [routerLink]="[userId() ? '/papers/of-team' : '/papers/of', id()]"
          data-e2e="documentsCard.open"
        >
          <span class="sk-grow sk-strong">{{ i18n.t('documents.all') }}</span>
          <sk-icon name="chevron" />
        </a>
      </section>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DocumentsCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DocumentsApi);
  readonly studentId = input('');
  readonly userId = input('');
  protected readonly id = computed(() => this.userId() || this.studentId());
  protected readonly ready = cardTexts(['documents', documentsDictionary]);
  private readonly person = signal<PersonDocuments | null>(null);
  private latest = 0;

  protected readonly rows = computed(() =>
    (this.person()?.states ?? []).map((s) => ({ id: s.kindId, name: s.name, look: statusLook(s.status) })),
  );

  constructor() {
    let shown = '';
    // A number of this person alone: what happens to another one is no reason to read again.
    const moved = computed(() => this.api.changed(this.id()));
    effect(() => {
      const id = this.id();
      moved();
      untracked(() => {
        if (shown !== id) this.person.set(null);
        shown = id;
        void this.load();
      });
    });
  }

  private async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const person = await this.api.of({ studentId: this.studentId(), userId: this.userId() });
      if (mine === this.latest) this.person.set(person);
    } catch (error) {
      if (mine !== this.latest) return;
      this.person.set(null);
      if (!refused(error, GrpcStatus.PERMISSION_DENIED)) console.warn('the documents of a person did not load', error);
    }
  }
}
