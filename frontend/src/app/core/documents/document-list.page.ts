import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { ActivatedRoute, RouterLink, RouterLinkActive } from '@angular/router';
import { GrpcStatus } from 'nggorpc';
import { DocumentStateMark, DocumentStatePerson, DocumentStatus } from '../../../gen/schulkern/core/v1/documents';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Field, Input } from '../../ui/field';
import { Icon } from '../../ui/icon';
import type { Role } from '../../../gen/schulkern/core/v1/session';
import { StepUp, StepUpCancelled } from '../auth/step-up';
import { I18n } from '../i18n/i18n';
import { KeptChoice, oneAtATime } from '../lists/kept-choice';
import { PeopleSearch } from '../lists/people-search';
import { PeopleTabs } from '../lists/people-tabs';
import { PlaceFilter, shownChoice } from '../lists/place-filter';
import { ListSearch } from '../lists/search';
import { STAFF_ROLES, numericDate, value } from '../people/labels';
import { saveFile } from '../save-file';
import { ROLE_KEYS } from '../shell/shell';
import { WayBack } from '../way-back';
import { DocumentStates, DocumentsApi, idOf, refused } from './documents.api';
import { STATUSES, statusLook } from './status';

/**
 * *Was fehlt noch?* (boards DocumentList, DocumentListPhone, DocumentListPdf; slices 9B.47, 9B.48; REQ-CUST-GOV-088, -089; UJ-17.S202, S205): every child, or every member
 * of the team, with the status of each kind, by site, level, class or function, kind, status and school year, on paper as it is shown, and the letters that are due. The server sends the list once; the filters work here.
 * Live.
 */
@Component({
  selector: 'sk-document-list-page',
  imports: [
    Button,
    Chip,
    Field,
    Icon,
    Input,
    NgTemplateOutlet,
    PeopleSearch,
    PeopleTabs,
    PlaceFilter,
    RouterLink,
    RouterLinkActive,
  ],
  templateUrl: './document-list.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class DocumentListPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(DocumentsApi);
  private readonly stepUp = inject(StepUp);
  private readonly document = inject(DOCUMENT);
  protected readonly value = value;
  protected readonly date = numericDate;
  protected readonly statuses = STATUSES;
  protected readonly idOf = idOf;
  /** The list of the team in the place of that of the children. */
  private readonly from = inject(ActivatedRoute).snapshot;
  protected readonly team = this.from.data['team'] === true;

  protected readonly list = signal<DocumentStates | null>(null);
  protected readonly failed = signal(false);
  protected readonly kept = new KeptChoice((c) => this.api.choose(c));
  protected readonly search = new ListSearch();
  private readonly pickedClass = signal('');
  private readonly pickedSite = signal('');
  private readonly pickedRole = signal('');
  private readonly pickedKind = signal('');
  // The notice about a document that was sent leads to what waits.
  protected readonly status = signal<DocumentStatus>(
    this.from.queryParamMap.has('waiting')
      ? DocumentStatus.DOCUMENT_STATUS_WAITING
      : DocumentStatus.DOCUMENT_STATUS_MISSING,
  );
  private readonly pickedYear = signal('');
  protected readonly busy = signal(false);
  protected readonly done = signal('');
  protected readonly problem = signal('');
  /** The kind whose letter she is asked about before it goes out. */
  protected readonly asking = signal('');
  private asked = '';

  private readonly people = computed(() => this.list()?.people ?? []);
  protected readonly choice = computed(() => {
    const head = this.list()?.head;
    return shownChoice(this.kept.picked(), head?.sites ?? [], head?.levels ?? [], this.people());
  });
  protected readonly pairs = this.people;
  /** The site and the function of the list of the team. */
  protected readonly siteId = computed(() =>
    this.list()?.head.sites.some((s) => s.id === this.pickedSite()) ? this.pickedSite() : '',
  );
  protected readonly roles = computed(() => {
    const held = new Set(this.people().flatMap((r) => r.roles));
    return STAFF_ROLES.filter((r) => held.has(r)).map((r) => ({ id: `${r}`, name: this.role(r) }));
  });
  protected readonly roleId = computed(() =>
    this.roles().some((r) => r.id === this.pickedRole()) ? this.pickedRole() : '',
  );
  private readonly there = computed(() => {
    // Whoever has no site works at every one.
    if (this.team)
      return this.people().filter(
        (r) =>
          (!this.siteId() || r.siteIds.length === 0 || r.siteIds.includes(this.siteId())) &&
          (!this.roleId() || r.roles.some((x) => `${x}` === this.roleId())),
      );
    const { siteId, levelId } = this.choice();
    return this.people().filter((r) => (!siteId || r.siteId === siteId) && (!levelId || r.levelId === levelId));
  });
  protected readonly classes = computed(() =>
    [...new Set(this.there().map((r) => r.className))]
      .filter(Boolean)
      .sort(new Intl.Collator(this.i18n.locale(), { numeric: true }).compare),
  );
  protected readonly className = computed(() =>
    this.classes().includes(this.pickedClass()) ? this.pickedClass() : '',
  );
  protected readonly kindId = computed(() =>
    this.list()?.kinds.some((k) => k.kindId === this.pickedKind()) ? this.pickedKind() : '',
  );
  /** The school years before this one of which there is a document, the newest first. */
  protected readonly years = computed(() =>
    [...new Set(this.people().flatMap((r) => r.marks.flatMap((m) => m.earlierYears)))].sort().reverse(),
  );
  protected readonly year = computed(() => (this.years().includes(this.pickedYear()) ? this.pickedYear() : ''));

  private readonly found = computed(() => {
    const [kinds, year, kindId, status] = [this.list()?.kinds ?? [], this.year(), this.kindId(), this.status()];
    return this.there()
      .filter((r) => !this.className() || r.className === this.className())
      .map((person) => ({
        person,
        name: `${person.lastName} ${person.firstName}`,
        group: this.team ? person.roles.map((r) => this.role(r)).join(', ') : person.className,
        marks: person.marks
          .map((m) => ({ kind: kinds[m.kind]!, mark: m, look: statusLook(year ? FILED : m.status) }))
          .filter(
            (x) =>
              (!kindId || x.kind.kindId === kindId) &&
              (year
                ? x.mark.earlierYears.includes(year)
                : status === DocumentStatus.DOCUMENT_STATUS_UNSPECIFIED || x.mark.status === status),
          ),
      }))
      .filter((r) => r.marks.length > 0)
      .sort((a, b) => a.name.localeCompare(b.name, this.i18n.locale()));
  });
  protected readonly of = computed(() => this.found().length);
  protected readonly rows = computed(() => this.search.find(this.found(), (r) => [r.name, r.group]));

  /** The letters that are due and have not gone out, with how many people it is missing from. */
  protected readonly letters = computed(() =>
    (this.list()?.kinds ?? [])
      .map((k, i) => ({ kind: k, missing: this.people().filter((r) => missing(r, i)).length }))
      .filter((k) => k.kind.sendOn && !k.kind.sentAt),
  );

  private latest = 0;
  private readonly load = oneAtATime(async () => {
    const call = ++this.latest;
    try {
      const list = await this.api.states(this.team);
      if (call !== this.latest) return;
      this.list.set(list);
      this.failed.set(false);
      this.kept.open(list.head.scope);
    } catch (error) {
      console.warn('the list of the documents did not load', error);
      this.failed.set(true);
    }
  });

  constructor() {
    const back = inject(WayBack);
    back.keep('documents.class', this.pickedClass);
    back.keep('documents.site', this.pickedSite);
    back.keep('documents.role', this.pickedRole);
    back.keep('documents.kind', this.pickedKind);
    back.keep('documents.status', this.status);
    back.keep('documents.year', this.pickedYear);
    effect(() => {
      this.api.changed();
      untracked(() => void this.load());
    });
  }

  protected again(): void {
    void this.load();
  }

  private role(role: Role): string {
    const key = ROLE_KEYS[role];
    return key ? this.i18n.t(key) : '';
  }

  protected pickSite(id: string): void {
    this.pickedSite.set(id);
  }

  protected pickRole(id: string): void {
    this.pickedRole.set(id);
  }

  protected pickClass(name: string): void {
    this.pickedClass.set(name);
  }

  protected pickKind(id: string): void {
    this.pickedKind.set(id);
  }

  protected pickStatus(status: string): void {
    this.status.set(Number(status));
  }

  protected pickYear(name: string): void {
    this.pickedYear.set(name);
  }

  protected ask(kindId: string): void {
    this.asked = crypto.randomUUID();
    this.asking.set(kindId);
    this.done.set('');
    this.problem.set('');
  }

  protected send(kindId: string): Promise<void> {
    return this.work(async () => {
      const n = await this.api.sendLetter(this.asked, kindId);
      this.asking.set('');
      this.done.set(
        this.i18n.t(
          this.team
            ? 'documents.team.letter.sent'
            : n === 1
              ? 'documents.letter.sent.one'
              : 'documents.letter.sent.other',
          { n },
        ),
      );
      await this.load();
    });
  }

  protected print(): Promise<void> {
    return this.work(async () => {
      const file = await this.api.print({
        search: this.search.printed(this.rows().map((r) => idOf(r.person))),
        ids: this.rows().map((r) => idOf(r.person)),
        kindId: this.kindId(),
        status: this.status(),
        team: this.team,
      });
      saveFile(this.document, file);
      this.done.set(this.i18n.t('documents.printed'));
    });
  }

  private async work(command: () => Promise<void>): Promise<void> {
    if (this.busy()) return;
    this.busy.set(true);
    this.done.set('');
    this.problem.set('');
    try {
      await this.stepUp.run(command, 'documents.stepup');
    } catch (error) {
      if (error instanceof StepUpCancelled) return;
      console.warn('the list of the documents was not handled', error);
      const sent = refused(error, GrpcStatus.FAILED_PRECONDITION, 'sent');
      this.problem.set(this.i18n.t(sent ? 'documents.letter.already' : 'documents.failed'));
      if (sent) await this.load();
    } finally {
      this.busy.set(false);
    }
  }
}

const FILED = DocumentStatus.DOCUMENT_STATUS_FILED;

/** Whoever does not work here yet gets no letter. */
const missing = (r: DocumentStatePerson, kind: number): boolean =>
  !r.startsOn &&
  r.marks.some((m: DocumentStateMark) => m.kind === kind && m.status === DocumentStatus.DOCUMENT_STATUS_MISSING);
