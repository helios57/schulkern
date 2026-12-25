import { DOCUMENT } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { DiagnosisRow } from '../../../gen/schulkern/health/v1/diagnoses';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { StepUp, StepUpCancelled, needsStepUp } from '../../core/auth/step-up';
import { I18n } from '../../core/i18n/i18n';
import { KeptChoice, oneAtATime } from '../../core/lists/kept-choice';
import { PeopleTabs } from '../../core/lists/people-tabs';
import { PlaceFilter, shownChoice } from '../../core/lists/place-filter';
import { checked, numericDate, value } from '../../core/people/labels';
import { officeView } from '../../core/people/office';
import { SessionStore } from '../../core/rpc/session.store';
import { saveFile } from '../../core/save-file';
import { WayBack } from '../../core/way-back';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import { DiagnosesApi, DiagnosisList } from './diagnoses.api';
import { matches } from './health';
import { closedKey } from './important-text';

/**
 * *Diagnosen* (boards Diagnoses, DiagnosesPhone; slice 9B.17; REQ-CUST-GOV-072; UJ-06.S85, S87, S88): the children with a diagnosis whom the reader may
 * read about, by site, level and class, with a search that reads the texts too. The server sends the list once; the filters work here. Opening and
 * printing ask for the second factor. The school admin prints what she sees, and finds the children who have left.
 */
@Component({
  selector: 'sk-diagnoses-page',
  imports: [Button, Chip, Field, Icon, Input, PeopleTabs, PlaceFilter, RouterLink],
  providers: [DiagnosesApi],
  templateUrl: './diagnoses.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DiagnosesPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DiagnosesApi);
  private readonly session = inject(SessionStore);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly checked = checked;
  protected readonly date = numericDate;
  protected readonly closedKey = closedKey;

  protected readonly list = signal<DiagnosisList | null>(null);
  protected readonly failed = signal(false);
  /** She closed the question for the second factor: the list stays shut until she opens it. */
  protected readonly shut = signal(false);
  /** Something changed, and reading it needs the second factor again. */
  protected readonly old = signal(false);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  protected readonly search = signal('');
  protected readonly missing = signal(false);
  protected readonly left = signal(false);
  protected readonly printing = signal(false);
  protected readonly printed = signal('');
  protected readonly notPrinted = signal(false);

  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);
  protected readonly office = computed(() => officeView(this.session.view()));
  private readonly by = computed(() => new Intl.Collator(this.i18n.locale(), { numeric: true }));
  private readonly children = computed(() => this.list()?.children ?? []);
  /** Those who are at the school and have a text. */
  protected readonly rows = computed(() => this.children().filter((r) => r.hasText && !r.leftOn));
  protected readonly gone = computed(() => this.children().filter((r) => r.leftOn));
  /** Those with a document the office has not looked at, whether there is a text or not. */
  protected readonly waiting = computed(() => this.children().filter((r) => r.waiting > 0));
  protected readonly choice = computed(() => {
    const head = this.list()?.head;
    return shownChoice(this.kept.picked(), head?.sites ?? [], head?.levels ?? [], this.rows());
  });
  private readonly there = computed(() => {
    const { siteId, levelId } = this.choice();
    return this.rows().filter((r) => (!siteId || r.siteId === siteId) && (!levelId || r.levelId === levelId));
  });
  /** The classes of the site and the level, by name. */
  protected readonly classes = computed(() =>
    [...new Map(this.there().map((r) => [r.classId, r.student?.className ?? '']))]
      .filter(([id]) => id)
      .map(([id, name]) => ({ id, name }))
      .sort((a, b) => this.by().compare(a.name, b.name)),
  );
  private readonly picked = signal('');
  /** The class she chose; one that is not there any more is all of them. */
  protected readonly classId = computed(() =>
    this.classes().some((c) => c.id === this.picked()) ? this.picked() : '',
  );
  protected readonly shown = computed(() => {
    const from = this.left()
      ? this.gone()
      : this.there().filter(
          (r) => (!this.classId() || r.classId === this.classId()) && (!this.missing() || !r.documentsHandedIn),
        );
    return from.filter((r) => matches(`${this.name(r)} ${lastFirst(r)} ${r.text?.text ?? ''}`, this.search()));
  });
  protected readonly count = computed(() => {
    const n = this.shown().length;
    return this.i18n.t(n === 1 ? 'lists.count.one' : 'lists.count.other', { n });
  });

  private latest = 0;

  private readonly load = oneAtATime(async () => {
    // Without the list nobody is asked twice: she opens it herself after she closed the question.
    if (this.shut()) return;
    const [first, call] = [this.list() === null, ++this.latest];
    try {
      this.show(call, await (first ? this.confirmed(() => this.api.list()) : this.api.list()));
    } catch (error) {
      if (error instanceof StepUpCancelled) this.shut.set(true);
      else if (needsStepUp(error)) this.old.set(true);
      else {
        console.warn('the list of the diagnoses did not load', error);
        this.failed.set(true);
      }
    }
  });

  constructor() {
    // She opens a child and comes back: the list is as she left it.
    const back = inject(WayBack);
    back.keep('diagnoses.search', this.search);
    back.keep('diagnoses.class', this.picked);
    back.keep('diagnoses.missing', this.missing);
    back.keep('diagnoses.left', this.left);
    effect(() => {
      this.api.changes();
      untracked(() => void this.load());
    });
  }

  protected name(r: DiagnosisRow): string {
    return `${r.student?.firstName ?? ''} ${r.student?.lastName ?? ''}`;
  }

  protected documents(r: DiagnosisRow): string {
    const n = r.documentCount;
    if (n === 0) return this.i18n.t('health.diagnosis.documents.none');
    return this.i18n.t(n === 1 ? 'health.diagnosis.documents.one' : 'health.diagnosis.documents.other', { n });
  }

  protected pickClass(id: string): void {
    this.picked.set(id);
  }

  private confirmed<T>(command: () => Promise<T>): Promise<T> {
    return this.stepUp.run(command, 'health.important.stepup');
  }

  /** Only the answer to the newest question is shown. */
  private show(call: number, list: DiagnosisList): void {
    if (call !== this.latest) return;
    this.list.set(list);
    this.failed.set(false);
    this.old.set(false);
    this.kept.open(list.head.scope);
  }

  /** Opens the list, or what changed in it, with the second factor. */
  protected async open(): Promise<void> {
    this.shut.set(false);
    const call = ++this.latest;
    try {
      this.show(call, await this.confirmed(() => this.api.list()));
    } catch (error) {
      if (error instanceof StepUpCancelled) {
        this.shut.set(this.list() === null);
        return;
      }
      console.warn('the list of the diagnoses did not load', error);
      this.failed.set(true);
    }
  }

  protected async print(): Promise<void> {
    if (this.printing()) return;
    this.printing.set(true);
    this.notPrinted.set(false);
    this.printed.set('');
    try {
      const request = { ...this.choice(), studentIds: this.shown().map((r) => r.student?.id ?? '') };
      saveFile(this.document, await this.confirmed(() => this.api.print(request)));
      this.printed.set(this.i18n.t('health.diagnoses.printed'));
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the diagnoses were not printed', error);
      this.notPrinted.set(true);
    } finally {
      this.printing.set(false);
    }
  }

  protected showAll(): void {
    this.search.set('');
    this.picked.set('');
    this.missing.set(false);
    void this.kept.pick({ siteId: '', levelId: '' });
  }
}

/** *Keller Leo*, as many people type a name. */
const lastFirst = (r: DiagnosisRow): string => `${r.student?.lastName ?? ''} ${r.student?.firstName ?? ''}`;
