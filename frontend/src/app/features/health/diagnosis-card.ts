import { DOCUMENT } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  Injector,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { GrpcStatus } from 'nggorpc';
import type { DiagnosisDocument, GetDiagnosisResponse } from '../../../gen/schulkern/health/v1/diagnoses';
import { StepUp, StepUpCancelled, needsStepUp } from '../../core/auth/step-up';
import { focusAfterRender } from '../../core/focus';
import { I18n, I18nKey } from '../../core/i18n/i18n';
import { cardTexts } from '../../core/lazy-card';
import { checked, numericDate, value, zurichDay } from '../../core/people/labels';
import { saveFile } from '../../core/save-file';
import { SaveNote } from '../../core/settings/save-note';
import { settingsDictionary } from '../../core/settings/settings.i18n';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { DiagnosesApi, DocumentRefused } from './diagnoses.api';
import { refusedWith, studentName } from './health';
import { closedKey, locked } from './important-text';

/** The longest text, as the server takes it. */
export const MAX_DIAGNOSIS = 2000;

const REFUSED: Readonly<Record<DocumentRefused['problem'], I18nKey>> = {
  type: 'health.diagnosis.refused.type',
  size: 'health.diagnosis.refused.size',
  too_many: 'health.diagnosis.refused.tooMany',
  other: 'health.diagnosis.refused.other',
};

/** What somebody types, bound to the child and the version it was opened on: a live change never resets it. */
interface Draft {
  readonly studentId: string;
  readonly rowVersion: bigint;
  readonly key: string;
  readonly text: string;
  readonly handedIn: boolean;
  readonly changed: boolean;
}

/**
 * *Diagnosen* of a child (boards Diagnosis, DiagnosisPhone, HealthProfile; slice 9B.17; REQ-CUST-GOV-072; UJ-06.S85, S86, S88, E84): the text, the
 * documents and who may read the text. Everybody sees here only what she may: a guardian sends documents and decides about the team, the office writes and
 * checks, the coach reads and opens, the team of the level reads the text. For staff it opens with the second factor. Live.
 */
@Component({
  selector: 'sk-diagnosis',
  imports: [Button, Chip, Field, Icon, Input, SaveNote],
  providers: [DiagnosesApi],
  template: `
    @if (data(); as d) {
      <section class="sk-card sk-vstack" aria-labelledby="dg-title" data-e2e="diagnosis">
        <h2 class="sk-h3 sk-m0" id="dg-title">{{ i18n.t('health.diagnosis.title') }}</h2>
        @if (family()) {
          <p class="sk-sm sk-muted sk-m0">{{ i18n.t('health.diagnosis.family', { name: name() }) }}</p>
        }
        @if (d.leftOn) {
          <p class="sk-sm sk-m0" data-e2e="diagnosis.left">
            {{ i18n.t('health.diagnosis.left', { date: date(d.leftOn) }) }}
          </p>
        }
        @if (draft(); as f) {
          <form class="sk-form" novalidate (submit)="$event.preventDefault(); save()">
            <sk-field [label]="i18n.t('health.diagnosis.title')" [help]="i18n.t('health.diagnosis.help')">
              <textarea
                skInput
                rows="7"
                [attr.maxlength]="max"
                [readOnly]="busy()"
                [value]="f.text"
                (input)="type({ text: value($event) })"
                data-e2e="diagnosis.text"
              ></textarea>
            </sk-field>
            <label class="sk-check"
              ><input
                type="checkbox"
                [checked]="f.handedIn"
                [disabled]="busy()"
                (change)="type({ handedIn: checked($event) })"
                data-e2e="diagnosis.handedIn"
              /><span>{{ i18n.t('health.diagnosis.handedIn') }}</span></label
            >
            <div class="sk-actions sk-hp-end">
              <button skButton [disabled]="busy()" (click)="close()" data-e2e="diagnosis.cancel">
                {{ i18n.t('health.cancel') }}
              </button>
              <button skButton variant="primary" type="submit" [disabled]="busy()" data-e2e="diagnosis.save">
                {{ i18n.t('health.save') }}
              </button>
            </div>
          </form>
        } @else {
          @if (d.text?.unreadable) {
            <p class="sk-error sk-m0" data-e2e="diagnosis.unreadable">{{ i18n.t(closedKey(d.text)) }}</p>
          } @else if (d.text?.text) {
            <p class="sk-hp-text sk-wrap-anywhere sk-m0" data-e2e="diagnosis.shown">{{ d.text?.text }}</p>
          } @else {
            <p class="sk-sm sk-muted sk-m0" data-e2e="diagnosis.none">{{ i18n.t('health.diagnosis.none') }}</p>
          }
          @if (meta()) {
            <p class="sk-xs sk-muted sk-num sk-m0" data-e2e="diagnosis.meta">{{ meta() }}</p>
          }
          <p class="sk-sm sk-m0" data-e2e="diagnosis.handedIn.value">
            {{ i18n.t(d.documentsHandedIn ? 'health.diagnosis.handedIn.yes' : 'health.diagnosis.handedIn.no') }}
          </p>
          @if (d.canChange && !locked(d.text)) {
            <button skButton class="sk-self-start" (click)="edit()" data-e2e="diagnosis.edit">
              <sk-icon name="edit" />{{ i18n.t('health.edit') }}
            </button>
          }
        }
        <sk-save-note
          okId="diagnosis.saved"
          badId="diagnosis.failed"
          [saved]="saved()"
          [failed]="problem()"
          [stale]="stale()"
          (reload)="reload()"
        />

        <h3 class="sk-h3 sk-m0">{{ i18n.t('health.diagnosis.documents') }}</h3>
        @if (d.documents.length > 0) {
          <ul class="sk-dg-files" data-e2e="diagnosis.documents">
            @for (f of d.documents; track f.id) {
              <li data-e2e="diagnosis.document">
                <span class="sk-dg-file">
                  <sk-icon name="file" />
                  <span class="sk-min0">
                    <span class="sk-strong sk-block sk-wrap-anywhere" data-e2e="diagnosis.document.name">{{
                      f.name || i18n.t('health.diagnosis.document')
                    }}</span>
                    <span class="sk-xs sk-muted sk-num sk-block" data-e2e="diagnosis.document.meta">{{ sent(f) }}</span>
                    @if (f.unreadable) {
                      <span class="sk-error sk-block" data-e2e="diagnosis.document.unreadable">{{
                        i18n.t('health.diagnosis.document.unreadable')
                      }}</span>
                    }
                  </span>
                </span>
                @if (f.checkedAt) {
                  <span skChip tone="ok" data-e2e="diagnosis.document.state"
                    ><sk-icon name="check" />{{ i18n.t('health.diagnosis.checked', { date: day(f.checkedAt) }) }}</span
                  >
                } @else {
                  <span skChip tone="accent" data-e2e="diagnosis.document.state"
                    ><sk-icon name="clock" />{{ i18n.t('health.diagnosis.waits') }}</span
                  >
                }
                <span class="sk-actions">
                  @if (f.canOpen) {
                    <button
                      skButton
                      [disabled]="working()"
                      [attr.aria-label]="i18n.t('health.diagnosis.open.of', { name: f.name })"
                      (click)="open(f)"
                      data-e2e="diagnosis.document.open"
                    >
                      <sk-icon name="download" />{{ i18n.t('health.diagnosis.open') }}
                    </button>
                  }
                  @if (d.canChange && !f.checkedAt) {
                    <button
                      skButton
                      variant="primary"
                      [disabled]="working()"
                      [attr.aria-label]="i18n.t('health.diagnosis.check.of', { name: f.name })"
                      (click)="check(f)"
                      data-e2e="diagnosis.document.check"
                    >
                      {{ i18n.t('health.diagnosis.check') }}
                    </button>
                  }
                  @if (f.canDelete && deleting() !== f.id) {
                    <button
                      skButton
                      [disabled]="working()"
                      [attr.aria-label]="i18n.t('health.diagnosis.delete.of', { name: f.name })"
                      (click)="deleting.set(f.id)"
                      data-e2e="diagnosis.document.delete"
                    >
                      <sk-icon name="trash" />{{ i18n.t('health.diagnosis.delete') }}
                    </button>
                  }
                </span>
                @if (f.canDelete && deleting() === f.id) {
                  <div class="sk-sheet sk-vstack" role="group" data-e2e="diagnosis.document.sure">
                    <p class="sk-m0">{{ i18n.t('health.diagnosis.delete.sure') }}</p>
                    <div class="sk-actions">
                      <button
                        skButton
                        [disabled]="working()"
                        (click)="deleting.set('')"
                        data-e2e="diagnosis.document.keep"
                      >
                        {{ i18n.t('health.cancel') }}
                      </button>
                      <button
                        skButton
                        variant="danger"
                        [disabled]="working()"
                        (click)="remove(f)"
                        data-e2e="diagnosis.document.gone"
                      >
                        {{ i18n.t('health.diagnosis.delete.yes') }}
                      </button>
                    </div>
                  </div>
                }
              </li>
            }
          </ul>
        } @else {
          <p class="sk-sm sk-muted sk-m0" data-e2e="diagnosis.documents.count">{{ count() }}</p>
        }
        <div role="status">
          @if (done()) {
            <p class="sk-sm sk-m0" data-e2e="diagnosis.documents.done">{{ done() }}</p>
          }
        </div>
        @if (refused()) {
          <p class="sk-error sk-m0" role="alert" data-e2e="diagnosis.documents.failed">{{ refused() }}</p>
        }
        @if (d.canUpload) {
          <label class="sk-btn sk-self-start sk-dg-upload" [class.sk-dg-busy]="working()">
            <input
              type="file"
              class="sk-vh"
              accept="application/pdf,image/jpeg,image/png"
              [disabled]="working()"
              (change)="upload($event)"
              data-e2e="diagnosis.upload"
            />
            <sk-icon name="plus" />{{ i18n.t(sending() ? 'health.diagnosis.sending' : 'health.diagnosis.upload') }}
          </label>
          <p class="sk-xs sk-muted sk-m0">
            {{ i18n.t(family() ? 'health.diagnosis.upload.family' : 'health.diagnosis.upload.help') }}
          </p>
        }

        @if (d.canAgree) {
          <label class="sk-check"
            ><input
              type="checkbox"
              [checked]="agreed()"
              [disabled]="ticked() !== null"
              (change)="agree($event)"
              data-e2e="diagnosis.agree"
            /><span>{{ i18n.t('health.diagnosis.agree', { name: name() }) }}</span></label
          >
          <p class="sk-xs sk-muted sk-m0" data-e2e="diagnosis.agree.meta">{{ consent() }}</p>
          @if (notAgreed()) {
            <p class="sk-error sk-m0" role="alert" data-e2e="diagnosis.agree.failed">
              {{ i18n.t('health.saveFailed') }}
            </p>
          }
        } @else if (d.canChange) {
          <p class="sk-xs sk-muted sk-m0" data-e2e="diagnosis.team">
            {{ i18n.t(d.teamReads ? 'health.diagnosis.team.yes' : 'health.diagnosis.team.no') }}
          </p>
        }
      </section>
    } @else if (denied()) {
      <div class="sk-empty" data-e2e="diagnosis.denied">
        <sk-icon name="lock" />
        <div>{{ i18n.t('health.diagnosis.denied') }}</div>
      </div>
    } @else if (failed()) {
      <div class="sk-vstack">
        <p class="sk-error sk-m0" role="alert" data-e2e="diagnosis.notLoaded">
          {{ i18n.t('health.diagnosis.failed') }}
        </p>
        <button skButton class="sk-self-start" (click)="show()" data-e2e="diagnosis.retry">
          {{ i18n.t('health.retry') }}
        </button>
      </div>
    } @else if (shut()) {
      <div class="sk-empty" data-e2e="diagnosis.shut">
        <sk-icon name="lock" />
        <div>{{ i18n.t('health.diagnosis.shut') }}</div>
        <button skButton variant="primary" (click)="show()" data-e2e="diagnosis.show">
          {{ i18n.t('health.important.show') }}
        </button>
      </div>
    }
  `,
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DiagnosisCard {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DiagnosesApi);
  private readonly stepUp = inject(StepUp);
  private readonly injector = inject(Injector);
  private readonly document = inject(DOCUMENT);
  private readonly host: HTMLElement = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly max = MAX_DIAGNOSIS;
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly day = zurichDay;
  protected readonly date = numericDate;
  protected readonly locked = locked;
  protected readonly closedKey = closedKey;
  readonly studentId = input.required<string>();
  /** Her guardian reads it, on the page of the family: no second factor is asked for. */
  readonly family = input(false);

  protected readonly data = signal<GetDiagnosisResponse | null>(null);
  readonly name = computed(() => studentName(this.data()?.student));
  protected readonly draft = signal<Draft | null>(null);
  protected readonly busy = signal(false);
  protected readonly saved = signal('');
  protected readonly problem = signal('');
  protected readonly stale = signal(false);
  protected readonly failed = signal(false);
  protected readonly denied = signal(false);
  /** The second factor is too old, or she closed the question for it. */
  protected readonly shut = signal(false);

  /** A document is on its way, opened, checked or deleted. */
  protected readonly working = signal(false);
  protected readonly sending = signal(false);
  protected readonly done = signal('');
  protected readonly refused = signal('');
  /** The document she is asked about before it is deleted. */
  protected readonly deleting = signal('');

  /** What she just ticked, until the server has answered. */
  protected readonly ticked = signal<boolean | null>(null);
  protected readonly notAgreed = signal(false);
  protected readonly agreed = computed(() => this.ticked() ?? this.data()?.teamReads ?? false);
  protected readonly consent = computed(() => {
    const d = this.data();
    if (!d?.consentAt) return this.i18n.t('health.diagnosis.agree.never');
    const [date, name] = [zurichDay(d.consentAt), d.consentByName];
    if (d.teamReads)
      return this.i18n.t(name ? 'health.diagnosis.agree.given' : 'health.diagnosis.agree.givenOn', { date, name });
    return this.i18n.t(name ? 'health.diagnosis.agree.revoked' : 'health.diagnosis.agree.revokedOn', { date, name });
  });
  protected readonly meta = computed(() => {
    const d = this.data();
    if (!d?.changedAt) return '';
    const [date, name] = [zurichDay(d.changedAt), d.changedByName];
    return this.i18n.t(name ? 'health.important.changedBy' : 'health.important.changed', { date, name });
  });
  protected readonly count = computed(() => {
    const n = this.data()?.documentCount ?? 0;
    if (n === 0) return this.i18n.t('health.diagnosis.documents.none');
    return this.i18n.t(n === 1 ? 'health.diagnosis.documents.one' : 'health.diagnosis.documents.other', { n });
  });

  /** Counts what was asked for: only the answer to the newest question is shown. */
  private latest = 0;
  /** The newest load, also one that a live change started meanwhile. */
  private loading: Promise<boolean> = Promise.resolve(false);

  constructor() {
    // The texts of a refused save.
    cardTexts(['settings', settingsDictionary]);
    effect(() => {
      const id = this.studentId();
      untracked(() => {
        this.latest++;
        this.data.set(null);
        this.busy.set(false);
        this.working.set(false);
        this.sending.set(false);
        this.ticked.set(null);
        this.notAgreed.set(false);
        this.quiet();
        this.close();
        if (id) void this.follow(true);
      });
    });
    effect(() => {
      const change = this.api.child();
      if (!change || (change.studentId && change.studentId !== untracked(this.studentId))) return;
      untracked(() => {
        // Whom the page refused may read it by now; one she shut stays shut.
        if (this.data() || this.denied()) void this.follow();
      });
    });
  }

  /** Something is typed or on its way that was not saved: the page asks before she goes. */
  typed(): boolean {
    return !!this.draft()?.changed || this.sending();
  }

  protected sent(f: DiagnosisDocument): string {
    const params = { date: zurichDay(f.uploadedAt), name: f.uploadedByName, size: sizeOf(this.i18n.locale(), f.size) };
    return this.i18n.t(f.uploadedByName ? 'health.diagnosis.sentBy' : 'health.diagnosis.sentOn', params);
  }

  private clear(): void {
    this.saved.set('');
    this.problem.set('');
    this.stale.set(false);
  }

  private quiet(): void {
    this.done.set('');
    this.refused.set('');
    this.deleting.set('');
  }

  private follow(asked = false): Promise<boolean> {
    return (this.loading = this.read(asked));
  }

  /** Waits for the newest load, an own one may have been overtaken by one of a live change, and says whether the page shows what applies now. */
  private async settled(): Promise<boolean> {
    let last: Promise<boolean>;
    let there: boolean;
    do {
      last = this.loading;
      there = await last;
    } while (last !== this.loading);
    return there;
  }

  private confirmed<T>(command: () => Promise<T>): Promise<T> {
    return this.stepUp.run(command, 'health.important.stepup');
  }

  /**
   * Reads what applies now. It asks for the second factor only when the page opens or at her click; otherwise the card closes instead of asking out of the
   * blue. What is typed stays either way.
   */
  private async read(asked: boolean): Promise<boolean> {
    const [id, call] = [this.studentId(), ++this.latest];
    const load = () => this.api.get(id);
    try {
      const data = await (asked ? this.confirmed(load) : load());
      if (call !== this.latest) return false;
      this.data.set(data);
      this.failed.set(false);
      this.denied.set(false);
      this.shut.set(false);
      return true;
    } catch (error) {
      if (call !== this.latest) return false;
      const refused = refusedWith(error, GrpcStatus.PERMISSION_DENIED);
      if (refused || error instanceof StepUpCancelled || needsStepUp(error)) {
        // Whoever has lost the right reads nothing more; a form she types in only waits for the second factor.
        if (refused || !this.draft()) this.data.set(null);
        if (refused) this.draft.set(null);
        this.denied.set(refused);
        this.shut.set(!refused);
        return false;
      }
      console.warn('the diagnoses did not load', error);
      this.failed.set(true);
      return false;
    }
  }

  protected show(): void {
    this.shut.set(false);
    this.failed.set(false);
    void this.follow(true);
  }

  protected edit(): void {
    const d = this.data();
    if (!d || locked(d.text)) return;
    this.clear();
    this.draft.set({
      studentId: this.studentId(),
      rowVersion: d.rowVersion,
      key: crypto.randomUUID(),
      text: d.text?.text ?? '',
      handedIn: d.documentsHandedIn,
      changed: false,
    });
    focusAfterRender(this.injector, this.host, 'textarea');
  }

  close(): void {
    const open = !!this.draft();
    this.draft.set(null);
    this.clear();
    if (open) focusAfterRender(this.injector, this.host, '[data-e2e="diagnosis.edit"]');
  }

  protected type(change: Partial<Pick<Draft, 'text' | 'handedIn'>>): void {
    // Other content is another command.
    this.draft.update((f) => (f ? { ...f, ...change, changed: true, key: crypto.randomUUID() } : f));
  }

  protected async save(): Promise<void> {
    const f = this.draft();
    if (!f || this.busy()) return;
    this.clear();
    this.busy.set(true);
    const here = () => f.studentId === this.studentId();
    try {
      const { key: idempotencyKey, studentId, rowVersion, text, handedIn: documentsHandedIn } = f;
      const answer = await this.confirmed(() =>
        this.api.save({ idempotencyKey, studentId, rowVersion, text, documentsHandedIn }),
      );
      if (!here()) return;
      this.draft.set(null);
      this.saved.set(this.i18n.t(answer.guardiansTold ? 'health.diagnosis.saved.told' : 'health.diagnosis.saved'));
      await this.follow();
    } catch (error) {
      if (!here() || error instanceof StepUpCancelled) return;
      console.warn('the diagnosis was not saved', error);
      this.stale.set(refusedWith(error, GrpcStatus.ABORTED));
      this.problem.set(this.i18n.t(this.stale() ? 'health.stale' : 'health.saveFailed'));
    } finally {
      if (here()) this.busy.set(false);
    }
  }

  /** Somebody else saved meanwhile: the form opens again on what applies now, at her click only. */
  protected async reload(): Promise<void> {
    const id = this.studentId();
    void this.follow(true);
    if (!(await this.settled()) || id !== this.studentId()) return;
    this.clear();
    if (locked(this.data()?.text)) this.problem.set(this.i18n.t('health.important.unreadable'));
    else this.edit();
  }

  /** Runs what changes or opens a document, one after the other, and says what became of it. */
  private async work(what: string, command: () => Promise<void>, done: I18nKey | null): Promise<void> {
    if (this.working()) return;
    const id = this.studentId();
    this.quiet();
    this.working.set(true);
    try {
      await (this.family() ? command() : this.confirmed(command));
      if (id !== this.studentId()) return;
      if (done) this.done.set(this.i18n.t(done));
      if (done) await this.follow();
    } catch (error) {
      if (id !== this.studentId() || error instanceof StepUpCancelled) return;
      console.warn(`${what} failed`, error);
      this.refused.set(this.i18n.t(why(error)));
      if (gone(error)) void this.follow();
    } finally {
      if (id === this.studentId()) {
        this.working.set(false);
        this.sending.set(false);
      }
    }
  }

  protected upload(event: Event): Promise<void> {
    const box = event.target as HTMLInputElement;
    const file = box.files?.[0];
    // The same file again is a choice too.
    box.value = '';
    if (!file || this.working()) return Promise.resolve();
    const id = this.studentId();
    this.sending.set(true);
    return this.work(
      'sending a document',
      () => this.api.upload(id, file),
      this.family() ? 'health.diagnosis.sent.family' : 'health.diagnosis.sent',
    );
  }

  protected open(f: DiagnosisDocument): Promise<void> {
    const id = this.studentId();
    return this.work('opening a document', async () => saveFile(this.document, await this.api.open(id, f.id)), null);
  }

  protected check(f: DiagnosisDocument): Promise<void> {
    const [key, id] = [crypto.randomUUID(), this.studentId()];
    return this.work('checking a document', () => this.api.check(key, id, f.id), 'health.diagnosis.check.done');
  }

  protected remove(f: DiagnosisDocument): Promise<void> {
    const [key, id] = [crypto.randomUUID(), this.studentId()];
    return this.work('deleting a document', () => this.api.remove(key, id, f.id), 'health.diagnosis.delete.done');
  }

  protected async agree(event: Event): Promise<void> {
    const [id, box] = [this.studentId(), event.target as HTMLInputElement];
    const on = box.checked;
    this.ticked.set(on);
    this.notAgreed.set(false);
    try {
      await this.api.agree(crypto.randomUUID(), id, on);
    } catch (error) {
      console.warn('the consent was not kept', error);
      if (id === this.studentId()) this.notAgreed.set(true);
    }
    if (id !== this.studentId()) return;
    void this.follow();
    await this.settled();
    if (id !== this.studentId()) return;
    this.ticked.set(null);
    // The browser ticked the box itself: an answer that comes before the page is drawn again would leave it so.
    box.checked = this.agreed();
  }
}

/** Whether the document is another one by now: the page shows what applies. */
const gone = (error: unknown): boolean =>
  refusedWith(error, GrpcStatus.NOT_FOUND) || refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'checked');

function why(error: unknown): I18nKey {
  if (error instanceof DocumentRefused) return REFUSED[error.problem];
  if (refusedWith(error, GrpcStatus.NOT_FOUND)) return 'health.diagnosis.gone';
  if (refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'checked')) return 'health.diagnosis.already';
  if (refusedWith(error, GrpcStatus.FAILED_PRECONDITION, 'unreadable')) return 'health.diagnosis.document.unreadable';
  return 'health.saveFailed';
}

/** *340 KB*, *1,2 MB*. */
export function sizeOf(locale: string, bytes: bigint): string {
  const n = Number(bytes);
  const [amount, unit, digits] = n < 1 << 20 ? [Math.max(1, Math.round(n / 1024)), 'KB', 0] : [n / (1 << 20), 'MB', 1];
  return `${new Intl.NumberFormat(locale, { maximumFractionDigits: digits }).format(amount)} ${unit}`;
}
