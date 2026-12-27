import {
  ChangeDetectionStrategy,
  Component,
  DOCUMENT,
  computed,
  effect,
  inject,
  signal,
  untracked,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { map } from 'rxjs';
import { Letter, ListLettersResponse } from '../../../gen/schulkern/core/v1/letters';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { BackLink } from '../back-link';
import { I18n } from '../i18n/i18n';
import { numericDate, zurichDateTime } from '../people/labels';
import { saveFile } from '../save-file';
import { SaveNote } from '../settings/save-note';
import { LettersApi, refused } from './letters.api';

/**
 * The letters of one child for the office (boards LetterList, LetterListPhone; slice 9B.49; REQ-CUST-COMM-032, -034; UJ-19.S51 to S53): each as it was written, with who has it in
 * Schulkern and who gets it by post, to open, send and delete. Live.
 */
@Component({
  selector: 'sk-child-letters-page',
  imports: [BackLink, Button, Chip, Icon, RouterLink, SaveNote],
  template: `
    <header class="sk-pagehead">
      <div>
        <a
          sk-back
          skButton
          variant="ghost"
          [type]="null"
          class="sk-btn--flush sk-self-start"
          [routerLink]="trial() ? '/letters' : ['/people', id()]"
          >{{ i18n.t(trial() ? 'letters.title' : 'letters.person') }}</a
        >
        <h1 class="sk-h1 sk-m0">{{ i18n.t('letters.title') }}</h1>
        @if (data()?.childName; as name) {
          <p class="sk-m0 sk-wrap-anywhere" data-e2e="letters.child">{{ name }}</p>
        }
      </div>
    </header>
    @if (failed(); as text) {
      <p class="sk-error sk-m0" role="alert" data-e2e="letters.unloaded">{{ text }}</p>
      <button skButton class="sk-self-start" (click)="load()">{{ i18n.t('letters.retry') }}</button>
    }
    <sk-save-note okId="letters.done" badId="letters.failed" [saved]="saved()" [failed]="problem()" />
    @if (data(); as all) {
      <a
        skButton
        variant="primary"
        [type]="null"
        class="sk-self-start"
        [routerLink]="[trial() ? '/letters/trial' : '/letters/of', id(), 'new']"
        data-e2e="letters.write"
        ><sk-icon name="plus" />{{ i18n.t('letters.write') }}</a
      >
      <ul class="sk-lt-list">
        @for (l of all.letters; track l.id) {
          <li class="sk-card" data-e2e="letters.letter">
            <div class="sk-min0">
              <h2 class="sk-h3 sk-m0 sk-wrap-anywhere" data-e2e="letters.letter.title">{{ l.title }}</h2>
              <span class="sk-sm sk-num sk-block" data-e2e="letters.letter.to">{{
                i18n.t('letters.letterOf', { day: numericDate(l.datedOn), to: l.addressedTo })
              }}</span>
              <span class="sk-xs sk-muted sk-num sk-block">{{
                i18n.t('letters.writtenBy', {
                  at: zurichDateTime(l.writtenAt),
                  name: l.writtenBy || i18n.t('letters.somebody'),
                })
              }}</span>
            </div>
            @if (l.forCommune) {
              <p class="sk-sm sk-m0" data-e2e="letters.forCommune">
                {{ i18n.t('letters.forCommune') }}
                <a routerLink="/letters/confirmations">{{ i18n.t('letters.toConfirmations') }}</a>
              </p>
            }
            @for (r of l.recipients; track $index) {
              <div class="sk-cluster" data-e2e="letters.recipient">
                <span class="sk-min0 sk-wrap-anywhere">{{ r.name }}</span>
                @if (r.sentAt) {
                  <span skChip tone="ok"
                    ><sk-icon name="check" />{{ i18n.t('letters.sentAt', { at: zurichDateTime(r.sentAt) }) }}</span
                  >
                } @else if (r.byPost) {
                  <span skChip><sk-icon name="mail" />{{ i18n.t('letters.byPost') }}</span>
                } @else {
                  <span skChip tone="warn"><sk-icon name="clock" />{{ i18n.t('letters.notSent') }}</span>
                }
              </div>
            } @empty {
              @if (!l.forCommune) {
                <div class="sk-cluster" data-e2e="letters.recipient">
                  <span skChip><sk-icon name="mail" />{{ i18n.t('letters.byPost') }}</span>
                </div>
              }
            }
            @if (removing() === l.id) {
              <p class="sk-m0">{{ i18n.t('letters.remove.ask') }}</p>
              <div class="sk-actions">
                <button skButton [disabled]="busy()" (click)="removing.set('')">{{ i18n.t('letters.cancel') }}</button>
                <button skButton variant="danger" [disabled]="busy()" (click)="remove(l)" data-e2e="letters.remove.yes">
                  {{ i18n.t('letters.remove.yes') }}
                </button>
              </div>
            } @else {
              <div class="sk-actions">
                <button
                  skButton
                  [disabled]="busy()"
                  [attr.aria-label]="[i18n.t('letters.open'), l.title].join(': ')"
                  (click)="open(l)"
                  data-e2e="letters.open"
                >
                  <sk-icon name="download" />{{ i18n.t('letters.open') }}
                </button>
                @if (l.maySend) {
                  <button
                    skButton
                    variant="primary"
                    [disabled]="busy()"
                    [attr.aria-label]="[i18n.t('letters.send'), l.title].join(': ')"
                    (click)="send(l)"
                    data-e2e="letters.send"
                  >
                    <sk-icon name="mail" />{{ i18n.t('letters.send') }}
                  </button>
                }
                @if (!l.forCommune) {
                  <button
                    skButton
                    [disabled]="busy()"
                    [attr.aria-label]="[i18n.t('letters.remove'), l.title].join(': ')"
                    (click)="removing.set(l.id)"
                    data-e2e="letters.remove"
                  >
                    <sk-icon name="trash" />{{ i18n.t('letters.remove') }}
                  </button>
                }
              </div>
            }
          </li>
        }
      </ul>
      @if (all.letters.length === 0) {
        <p class="sk-empty" data-e2e="letters.none">{{ i18n.t('letters.none') }}</p>
      }
    }
  `,
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class ChildLettersPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LettersApi);
  private readonly document = inject(DOCUMENT);
  /** The child, from the address. */
  protected readonly id = toSignal(inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')), {
    initialValue: '',
  });
  /** From the route: she only comes for a trial. */
  protected readonly trial = signal(inject(ActivatedRoute).snapshot.data['trial'] === true);
  protected readonly numericDate = numericDate;
  protected readonly zurichDateTime = zurichDateTime;
  private readonly about = computed(() =>
    this.trial() ? { studentId: '', trialChildId: this.id() } : { studentId: this.id(), trialChildId: '' },
  );
  protected readonly data = signal<ListLettersResponse | undefined>(undefined);
  protected readonly failed = signal('');
  protected readonly removing = signal('');
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  private latest = 0;

  constructor() {
    effect(() => {
      this.about();
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    const mine = ++this.latest;
    try {
      const data = await this.api.of(this.about());
      if (mine !== this.latest) return;
      this.data.set(data);
      this.failed.set('');
    } catch (error) {
      console.warn('the letters did not load', error);
      if (mine !== this.latest) return;
      // Whom she may not write about any more, and who is gone, leaves nothing on the page.
      if (refused(error, GrpcStatus.PERMISSION_DENIED) || refused(error, GrpcStatus.NOT_FOUND))
        this.data.set(undefined);
      this.failed.set(whyNot(this.i18n, error));
    }
  }

  private async run(what: () => Promise<string>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.saved.set('');
    this.problem.set('');
    this.removing.set('');
    try {
      this.saved.set(await what());
    } catch (error) {
      console.warn('the letter did not go', error);
      this.problem.set(whyNot(this.i18n, error, 'letters.failed'));
    } finally {
      this.busy.set(false);
    }
  }

  protected open(l: Letter): Promise<void> {
    return this.run(async () => {
      saveFile(this.document, await this.api.open(l.id));
      return '';
    });
  }

  protected send(l: Letter): Promise<void> {
    return this.run(async () => {
      const n = await this.api.send(crypto.randomUUID(), l.id);
      await this.load();
      return this.i18n.t(n === 1 ? 'letters.sent.one' : 'letters.sent.other', { n });
    });
  }

  protected remove(l: Letter): Promise<void> {
    return this.run(async () => {
      await this.api.remove(crypto.randomUUID(), l.id);
      await this.load();
      return this.i18n.t('letters.removed');
    });
  }
}

/** Why a page about a child shows nothing, or something did not go. */
export function whyNot(
  i18n: Pick<I18n, 't'>,
  error: unknown,
  otherwise: 'letters.unloaded' | 'letters.failed' = 'letters.unloaded',
): string {
  if (refused(error, GrpcStatus.PERMISSION_DENIED, 'student')) return i18n.t('letters.ownChild');
  if (refused(error, GrpcStatus.NOT_FOUND, 'trial_child')) return i18n.t('letters.trial.gone');
  if (refused(error, GrpcStatus.NOT_FOUND, 'letter')) return i18n.t('letters.gone');
  if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'unreadable')) return i18n.t('letters.unreadable');
  if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'commune')) return i18n.t('letters.forCommune');
  if (refused(error, GrpcStatus.FAILED_PRECONDITION, 'by_post')) return i18n.t('letters.onlyPost');
  return i18n.t(otherwise);
}
