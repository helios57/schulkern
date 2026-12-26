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

/** *Dokumente* on the page of a child (board PersonDetail; slice 9B.47; UJ-17.S201): each kind the reader may see with its status, and the way to the files. For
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
        <a class="sk-row" [routerLink]="['/papers/of', studentId()]" data-e2e="documentsCard.open">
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
  readonly studentId = input.required<string>();
  protected readonly ready = cardTexts(['documents', documentsDictionary]);
  private readonly person = signal<PersonDocuments | null>(null);
  private latest = 0;

  protected readonly rows = computed(() =>
    (this.person()?.states ?? []).map((s) => ({ id: s.kindId, name: s.name, look: statusLook(s.status) })),
  );

  constructor() {
    let shown = '';
    // A number of this child alone: what happens to another one is no reason to read again.
    const moved = computed(() => this.api.changed(this.studentId()));
    effect(() => {
      const id = this.studentId();
      moved();
      untracked(() => {
        if (shown !== id) this.person.set(null);
        shown = id;
        void this.load(id);
      });
    });
  }

  private async load(id: string): Promise<void> {
    const mine = ++this.latest;
    try {
      const person = await this.api.of(id);
      if (mine === this.latest) this.person.set(person);
    } catch (error) {
      if (mine !== this.latest) return;
      this.person.set(null);
      if (!refused(error, GrpcStatus.PERMISSION_DENIED)) console.warn('the documents of a child did not load', error);
    }
  }
}
