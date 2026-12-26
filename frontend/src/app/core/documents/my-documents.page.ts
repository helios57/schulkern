import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChildren,
} from '@angular/core';
import type { ListMyDocumentsResponse } from '../../../gen/schulkern/core/v1/documents';
import { Button } from '../../ui/button';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { DocumentsApi, idOf } from './documents.api';
import { PersonDocumentsView } from './person-documents';

/** *Dokumente* of the family and of a member of the team (boards SchoolDocuments, SchoolDocumentsPhone; slices 9B.47, 9B.48; UJ-17.S200, S204): each child, and herself, with
 * what the school needs, what is there and what is missing. Live. */
@Component({
  selector: 'sk-my-documents-page',
  imports: [Button, LeaveQuestion, PersonDocumentsView],
  providers: [Leave],
  template: `
    <header class="sk-pagehead">
      <h1 class="sk-h1">{{ i18n.t('documents.mine') }}</h1>
    </header>
    <sk-leave />
    <p class="sk-m0">{{ i18n.t('documents.lead') }}</p>
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="documents.unloaded">{{ i18n.t('documents.unloaded') }}</p>
      <button skButton class="sk-self-start" (click)="load()">{{ i18n.t('documents.retry') }}</button>
    }
    @if (people(); as all) {
      @for (p of all; track idOf(p)) {
        <section
          class="sk-vstack"
          [attr.aria-label]="p.name"
          [attr.data-e2e]="p.userId ? 'documents.own' : 'documents.child'"
        >
          <h2 class="sk-h2 sk-m0" data-e2e="documents.child.name">
            {{ p.userId ? i18n.t('documents.team.own') : p.name }}
          </h2>
          <sk-person-documents [person]="p" [family]="true" (changed)="load()" />
        </section>
      } @empty {
        <p class="sk-empty" data-e2e="documents.nobody">{{ i18n.t('documents.nobody') }}</p>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class MyDocumentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DocumentsApi);
  private readonly leave = inject(Leave);
  protected readonly idOf = idOf;
  private readonly mine = signal<ListMyDocumentsResponse | undefined>(undefined);
  protected readonly people = computed(() => {
    const m = this.mine();
    return m && [...m.people, ...(m.own ? [m.own] : [])];
  });
  protected readonly failed = signal(false);
  private readonly views = viewChildren(PersonDocumentsView);
  private latest = 0;

  constructor() {
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
    this.leave.watch({
      dirty: () => this.views().some((v) => v.typed()),
      discard: () => this.views().forEach((v) => v.close()),
    });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const found = await this.api.mine();
      if (mine !== this.latest) return;
      this.mine.set(found);
      this.failed.set(false);
    } catch (error) {
      console.warn('the documents did not load', error);
      if (mine === this.latest) this.failed.set(true);
    }
  }
}
