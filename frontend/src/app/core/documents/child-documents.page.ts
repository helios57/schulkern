import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import type { PersonDocuments } from '../../../gen/schulkern/core/v1/documents';
import { Button } from '../../ui/button';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { Leave, LeaveQuestion } from '../leave';
import { DocumentsApi, refused } from './documents.api';
import { PersonDocumentsView } from './person-documents';

/** *Dokumente* of one child for the staff, or of one member of the team (boards ChildDocuments, ChildDocumentsPhone; slices 9B.47, 9B.48; UJ-17.S201, S204): what the
 * list, her page and a notice open. Live. */
@Component({
  selector: 'sk-child-documents-page',
  imports: [BackLink, Button, Icon, LeaveQuestion, PersonDocumentsView, RouterLink],
  providers: [Leave],
  template: `
    <header class="sk-pagehead">
      <div>
        <a sk-back skButton variant="ghost" class="sk-btn--flush sk-self-start" [routerLink]="['/people', id()]">{{
          i18n.t('documents.person')
        }}</a>
        <h1 class="sk-h1" data-e2e="documents.of">{{ title() }}</h1>
      </div>
    </header>
    <sk-leave />
    @if (failed()) {
      <p class="sk-error sk-m0" role="alert" data-e2e="documents.unloaded">{{ i18n.t('documents.unloaded') }}</p>
      <button skButton class="sk-self-start" (click)="load()">{{ i18n.t('documents.retry') }}</button>
    }
    @if (denied()) {
      <div class="sk-empty" data-e2e="documents.denied">
        <sk-icon name="lock" />
        <div>{{ i18n.t('documents.denied') }}</div>
      </div>
    }
    @if (person(); as p) {
      @if (p.left) {
        <p class="sk-sm sk-m0" data-e2e="documents.left">
          {{ i18n.t(team ? 'documents.team.left' : 'documents.left') }}
        </p>
      }
      <sk-person-documents [person]="p" (changed)="load()" />
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildDocumentsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DocumentsApi);
  private readonly leave = inject(Leave);
  protected readonly team = inject(ActivatedRoute).snapshot.data['team'] === true;
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  protected readonly person = signal<PersonDocuments | null>(null);
  protected readonly failed = signal(false);
  protected readonly denied = signal(false);
  private readonly view = viewChild(PersonDocumentsView);
  protected readonly title = computed(() => {
    const name = this.person()?.name;
    return name ? this.i18n.t('documents.of', { name }) : this.i18n.t('documents.title');
  });
  private latest = 0;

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
    this.leave.watch({ dirty: () => this.view()?.typed() ?? false, discard: () => this.view()?.close() });
  }

  mayLeave(): boolean | Promise<boolean> {
    return this.leave.mayLeave();
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const person = await this.api.of(
        this.team ? { studentId: '', userId: this.id() } : { studentId: this.id(), userId: '' },
      );
      if (mine !== this.latest) return;
      this.person.set(person);
      this.failed.set(false);
      this.denied.set(false);
    } catch (error) {
      if (mine !== this.latest) return;
      const denied = refused(error, GrpcStatus.PERMISSION_DENIED);
      this.denied.set(denied);
      this.failed.set(!denied);
      // Whoever has lost the right reads nothing more.
      if (denied) this.person.set(null);
      else console.warn('the documents of a person did not load', error);
    }
  }
}
