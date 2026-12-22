import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import {
  Candidate,
  GetOfferingEnrolmentsResponse,
  StudentEnrolResult,
} from '../../../../gen/schulkern/epochs/v1/enrolments';
import { Offering } from '../../../../gen/schulkern/epochs/v1/offerings';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Button } from '../../../ui/button';
import { Chip } from '../../../ui/chip';
import { Icon } from '../../../ui/icon';
import { EnrolmentsApi } from './enrolments.api';
import { classesOf, holdsPlace, listed, nobodyLines, skippedLine, warningLine } from './several';

/**
 * *Schülerinnen und Schüler hinzufügen* and *Ganze Klasse hinzufügen* of the school admin (board OfferingDetail and
 * OfferingDetailPhone; slice 2D.5, UJ-17.S57, S66, E37): several students in one step, after the window and over the
 * maximum, with one reason for the run. The server's preview names the warnings of every picked student before anything
 * is saved; one that holds a place already or does not see the offering's grid is left out and says so.
 */
@Component({
  selector: 'sk-several-panel',
  imports: [Button, Chip, Icon],
  templateUrl: './several-panel.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class SeveralPanel {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EnrolmentsApi);
  protected readonly value = value;

  /** Which panel: a picker with a search and a class filter, or one class at a time. */
  readonly mode = input.required<'students' | 'class'>();
  readonly offering = input.required<Offering>();
  /** Everyone enrolled in the school today with her state in this offering. */
  readonly pool = input.required<readonly Candidate[]>();
  /** The roster after a run. */
  readonly saved = output<GetOfferingEnrolmentsResponse>();
  /** The panel opens: a page that reads its pool lazily asks for it now (TeacherModule, slice 2D.20). */
  readonly opening = output<void>();
  /** A run saved, whatever the answer holds: a page that reads its own data again listens to this. */
  readonly done = output<void>();

  protected readonly open = signal(false);
  protected readonly query = signal('');
  protected readonly klass = signal('');
  protected readonly picked = signal<readonly string[]>([]);
  protected readonly results = signal<ReadonlyMap<string, StudentEnrolResult>>(new Map());
  protected readonly reason = signal('');
  protected readonly reasonMissing = signal(false);
  protected readonly busy = signal(false);
  /** The preview of the current selection has not come back: nothing unpreviewed is sent. */
  protected readonly previewing = signal(false);
  protected readonly failed = signal(false);
  protected readonly note = signal('');
  /** A key per picked set: a repeated click or a retry saves once. */
  private key = crypto.randomUUID();
  /** The newest preview wins. */
  private asked = 0;

  /** The prefix of the test IDs: the two panels sit on one page. */
  protected readonly id = computed(() => (this.mode() === 'class' ? 'severalClass' : 'severalStudents'));
  /** The students the panel offers: the whole-class panel only those of a class the caller may enrol as a whole (a coach's coachees of another class are not). */
  private readonly offered = computed(() =>
    this.mode() === 'class' ? this.pool().filter((c) => c.wholeClass) : this.pool(),
  );
  protected readonly classes = computed(() => classesOf(this.offered()));
  protected readonly rows = computed(() => listed(this.offered(), this.query(), this.klass(), this.mode() === 'class'));
  /** The students the run would save, and whether any of them gets a warning. */
  protected readonly savable = computed(() =>
    this.picked().filter((id) => {
      const r = this.results().get(id);
      return !!r && r.skipped === '';
    }),
  );
  /** Some student gets a warning that is hers to override: the run then needs its reason (an entry that waits does not). */
  protected readonly warned = computed(() =>
    this.savable().some((id) => {
      const r = this.results().get(id);
      return !!r && r.warnings.length > 0 && !r.pending;
    }),
  );
  /** Some student gets a warning at all, also one that makes her entry wait for the teacher or the coach. */
  protected readonly anyWarning = computed(() =>
    this.savable().some((id) => (this.results().get(id)?.warnings.length ?? 0) > 0),
  );
  /** The number stands on the button only when somebody is enrolled. */
  protected readonly submitText = computed(() => {
    const n = this.savable().length;
    if (n === 0) return this.i18n.t('epochs.several.submit.none');
    return this.i18n.t(this.anyWarning() ? 'epochs.several.submit.warned' : 'epochs.several.submit', { n });
  });
  /** What to do first while nobody is ticked, else empty. */
  protected readonly firstStep = computed(() => {
    if (this.picked().length > 0) return '';
    return this.i18n.t(
      this.mode() === 'class' && this.klass() === '' ? 'epochs.several.none.class' : 'epochs.several.none.pick',
    );
  });
  /** Why none of the ticked students can be enrolled, and the way forward (issue 360). */
  protected readonly nobody = computed(() => {
    if (this.previewing() || this.savable().length > 0) return [];
    return nobodyLines(
      this.i18n,
      this.picked().flatMap((id) => this.results().get(id) ?? []),
    );
  });
  protected readonly title = computed(() =>
    this.i18n.t(this.mode() === 'class' ? 'epochs.several.class.open' : 'epochs.several.students.open'),
  );

  protected toggleOpen(): void {
    this.open.set(!this.open());
    if (this.open()) {
      this.note.set('');
      this.opening.emit();
    }
  }

  protected isPicked(id: string): boolean {
    return this.picked().includes(id);
  }

  protected resultOf(id: string): StudentEnrolResult | undefined {
    return this.isPicked(id) ? this.results().get(id) : undefined;
  }

  protected warningLine(code: string, r: StudentEnrolResult): string {
    return warningLine(this.i18n, code, r, this.offering());
  }

  protected skippedLine(why: string): string {
    return skippedLine(this.i18n, why);
  }

  protected holds(c: Candidate): boolean {
    return holdsPlace(c);
  }

  /** A student ticked or unticked: the preview is asked again. */
  protected async toggle(id: string): Promise<void> {
    await this.pick(this.isPicked(id) ? this.picked().filter((x) => x !== id) : [...this.picked(), id]);
  }

  /** The whole-class panel: the class, everyone in it who holds no place yet is ticked; single ones are unticked after. */
  protected async chooseClass(name: string): Promise<void> {
    this.klass.set(name);
    await this.pick(
      name === ''
        ? []
        : this.offered()
            .filter((c) => c.className === name && !holdsPlace(c))
            .map((c) => c.studentId),
    );
  }

  protected setClassFilter(name: string): void {
    this.klass.set(name);
  }

  private async pick(ids: readonly string[]): Promise<void> {
    this.picked.set(ids);
    this.key = crypto.randomUUID();
    this.failed.set(false);
    this.note.set('');
    const mine = ++this.asked;
    this.previewing.set(ids.length > 0);
    if (ids.length === 0) {
      this.results.set(new Map());
      return;
    }
    try {
      const answer = await this.api.enrolStudents(crypto.randomUUID(), this.offering().id, ids, '', true);
      if (mine === this.asked) this.results.set(new Map(answer.results.map((r) => [r.studentId, r])));
    } catch (error) {
      console.warn('the warnings of the students did not load', error);
      if (mine === this.asked) this.failed.set(true);
    } finally {
      if (mine === this.asked) this.previewing.set(false);
    }
  }

  /** *Trotzdem einschreiben*: with warnings only with a reason; nothing is saved without one. */
  protected async submit(): Promise<void> {
    if (this.busy() || this.previewing() || this.savable().length === 0) return;
    const reason = this.reason().trim();
    this.reasonMissing.set(this.warned() && reason === '');
    if (this.reasonMissing()) return;
    this.busy.set(true);
    try {
      const answer = await this.api.enrolStudents(this.key, this.offering().id, this.picked(), reason, false);
      const left = answer.results.filter((r) => r.skipped !== '').length;
      // A class teacher's entries before the draw are requests, not enrolments: the line says so.
      const asked = answer.results.filter((r) => r.saved && r.requested).length;
      const n = answer.enrolled - asked;
      this.note.set(
        asked > 0
          ? this.i18n.t(
              n > 0
                ? left > 0
                  ? 'epochs.several.done.mixedLeft'
                  : 'epochs.several.done.mixed'
                : left > 0
                  ? 'epochs.several.done.requestedLeft'
                  : 'epochs.several.done.requested',
              { n, asked, left },
            )
          : this.i18n.t(left > 0 ? 'epochs.several.done.left' : 'epochs.several.done', { n, left }),
      );
      this.picked.set([]);
      this.results.set(new Map());
      this.reason.set('');
      this.query.set('');
      this.key = crypto.randomUUID();
      this.failed.set(false);
      this.open.set(false);
      this.done.emit();
      if (answer.offering) this.saved.emit(answer.offering);
    } catch (error) {
      console.warn('the students were not enrolled', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
