import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ListOpenFieldsResponse,
  YearReport,
  YearReportFieldChild,
  YearReportFieldGroup,
} from '../../../gen/schulkern/learning/v1/year_report';
import { LocalDate } from '../../../gen/schulkern/common/v1/types';
import { Role } from '../../../gen/schulkern/core/v1/session';
import { PeopleSearch } from '../../core/lists/people-search';
import { ListSearch } from '../../core/lists/search';
import { SessionStore } from '../../core/rpc/session.store';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, zurichDateTime } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { Held } from './held';
import { CoacheeList } from './coachee-list';
import { isOpen } from './labels';
import { LearningApi } from './learning.api';
import { LeaveAsk } from './leave';
import { queryParam } from './params';
import { FieldHolder, ReportField } from './report-field';
import { ReportTabs } from './report-tabs';
import { TextDraft } from './text-draft';

/**
 * *Noch offen* (board YearReportTodo; slices 6B.4, 6B.7; REQ-CUST-ACAD-072, -073; UJ-02.S84, S85, S87-S89, E92): the children of one of her offerings,
 * of the modules of a subject or of a field that names her, each with the field in place, and above them what is missing in the reports she answers for; the description of an offering is written once above them. The offering stands in the
 * address, the texts save as they are typed, and the page follows live like a report.
 */
@Component({
  selector: 'sk-yr-open-page',
  imports: [Button, Chip, CoacheeList, Icon, LeaveAsk, PeopleSearch, ReportField, ReportTabs, RouterLink, TextDraft],
  templateUrl: './open.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OpenFieldsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);
  private readonly session = inject(SessionStore);

  /** The query parameter: the group that is shown. */
  readonly group = queryParam('group');

  protected readonly held = new Held<ListOpenFieldsResponse>(() => this.api.openFields());
  protected readonly data = this.held.value;
  protected readonly failed = signal(false);
  protected readonly guide = signal(false);
  protected readonly shown = computed<YearReportFieldGroup | undefined>(() => {
    const groups = this.data()?.groups ?? [];
    return groups.find((g) => idOf(g) === this.group()) ?? groups[0];
  });

  /** It hides children and nothing else: a field that is being typed stays where it is, and what is left to write counts everybody. */
  protected readonly search = new ListSearch();
  protected readonly found = computed(() => {
    const [d, group] = [this.data(), this.shown()];
    const children = this.search.find(group?.children ?? [], (c) => [c.name, c.className]);
    const coachees = this.search.find(d?.coachees ?? [], (c) => [c.name, c.className]);
    const earlier = this.search.find(d?.earlier ?? [], (c) => [c.name, c.className]);
    return { ids: new Set(children.map((c) => c.studentId)), coachees, earlier };
  });
  protected readonly size = computed(() => {
    const f = this.found();
    return new Set([...f.ids, ...f.coachees.map((c) => c.studentId), ...f.earlier.map((c) => c.studentId)]).size;
  });
  protected readonly of = computed(() => {
    const [d, group] = [this.data(), this.shown()];
    const all = [...(group?.children ?? []), ...(d?.coachees ?? []), ...(d?.earlier ?? [])];
    return new Set(all.map((c) => c.studentId)).size;
  });

  constructor() {
    effect(() => {
      this.api.changes();
      this.api.reports();
      this.api.modules();
      untracked(() => void this.load());
    });
  }

  protected async load(): Promise<void> {
    try {
      await this.held.reload();
      this.failed.set(false);
    } catch (error) {
      console.warn('the open fields did not load', error);
      this.failed.set(true);
    }
  }

  protected readonly idOf = idOf;

  protected left(g: YearReportFieldGroup): number {
    return g.children.filter((c) => c.field && isOpen(c.field)).length + (g.general && !g.general.text ? 1 : 0);
  }

  /** Nothing waits for her, and there was something to write. */
  protected readonly complete = computed(() => {
    const d = this.data();
    return d !== undefined && d.open === 0 && d.groups.length > 0;
  });
  protected readonly admin = computed(() => this.session.view() === Role.ROLE_SCHOOL_ADMIN);

  protected dateOf(d: LocalDate | undefined): string {
    return numericDate(d);
  }

  protected earlier(d: ListOpenFieldsResponse): string {
    const n = d.earlier.length;
    return this.i18n.t(n === 1 ? 'learning.earlier.one' : 'learning.earlier.other', {
      n,
      year: d.earlier[0]?.yearName ?? '',
    });
  }

  protected opensOn(): string {
    return numericDate(this.data()?.opensOn);
  }

  /** The field of a child as a report of its own, so it is the same field as in her report, with the same rules. */
  protected reportOf(g: YearReportFieldGroup, c: YearReportFieldChild): YearReport {
    return YearReport.fromPartial({
      studentId: c.studentId,
      academicYearId: this.data()?.academicYearId ?? '',
      firstName: c.name,
      language: g.language,
      sections: [{ fields: c.field ? [c.field] : [] }],
    });
  }

  /** The fields somebody writes in or whose text is not saved: they stay in sight whatever is searched for. */
  protected readonly keeping = signal<ReadonlySet<string>>(new Set());
  protected readonly keyOf = (g: YearReportFieldGroup, c: YearReportFieldChild) => `${idOf(g)} ${c.studentId}`;

  protected keep(g: YearReportFieldGroup, c: YearReportFieldChild, kept: boolean): void {
    const key = this.keyOf(g, c);
    if (this.keeping().has(key) === kept) return;
    const next = new Set(this.keeping());
    if (kept) next.add(key);
    else next.delete(key);
    this.keeping.set(next);
  }

  private readonly holders = new Map<string, FieldHolder>();

  protected holderOf(g: YearReportFieldGroup, c: YearReportFieldChild): FieldHolder {
    const key = this.keyOf(g, c);
    const found = this.holders.get(key);
    if (found) return found;
    const pick = (all: ListOpenFieldsResponse): YearReport => {
      const group = all.groups.find((x) => idOf(x) === idOf(g)) ?? g;
      return this.reportOf(group, group.children.find((x) => x.studentId === c.studentId) ?? c);
    };
    const made: FieldHolder = {
      save: (job, stop) => this.held.save(job, stop),
      act: (job) => this.held.act((all) => job(pick(all))),
      reload: async () => pick(await this.held.reload()),
    };
    this.holders.set(key, made);
    return made;
  }

  protected generalText(g: YearReportFieldGroup): SavedText {
    return { text: g.general!.text, version: g.general!.rowVersion, by: g.general!.updatedByName };
  }

  protected generalBy(g: YearReportFieldGroup): string {
    const x = g.general!;
    if (x.updatedByName)
      return this.i18n.t('learning.field.lastBy', {
        name: x.updatedByName,
        when: x.updatedAt ? zurichDateTime(x.updatedAt) : '',
      });
    return x.draft && x.text ? this.i18n.t('learning.general.draft') : '';
  }

  protected generalSaver(g: YearReportFieldGroup) {
    const { moduleId } = g;
    const { academicYearId } = this.data()!;
    return (text: string, rowVersion: bigint, stop: AbortSignal) =>
      this.held.save(() => this.api.saveGeneral({ moduleId, academicYearId, rowVersion, text }, stop), stop);
  }

  protected generalLatest(g: YearReportFieldGroup) {
    const { moduleId } = g;
    return async (): Promise<SavedText> => {
      const now = (await this.held.reload()).groups.find((x) => x.moduleId === moduleId);
      return this.generalText(now ?? g);
    };
  }
}

/** An offering by its module, the text of a subject by its block. */
function idOf(g: YearReportFieldGroup): string {
  const key = g.children[0]?.field?.key;
  return g.moduleId || (key ? key.blockId + key.itemId : g.title);
}
