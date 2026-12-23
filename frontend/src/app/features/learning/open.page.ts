import { ChangeDetectionStrategy, Component, computed, effect, inject, signal, untracked } from '@angular/core';
import { RouterLink } from '@angular/router';
import {
  ListOpenFieldsResponse,
  YearReport,
  YearReportFieldChild,
  YearReportFieldGroup,
} from '../../../gen/schulkern/learning/v1/year_report';
import { SavedText } from '../../core/drafts/draft-field';
import { I18n } from '../../core/i18n/i18n';
import { numericDate, zurichDateTime } from '../../core/people/labels';
import { Button } from '../../ui/button';
import { Chip } from '../../ui/chip';
import { Icon } from '../../ui/icon';
import { Held } from './held';
import { isOpen } from './labels';
import { LearningApi } from './learning.api';
import { LeaveAsk } from './leave';
import { queryParam } from './params';
import { FieldHolder, ReportField } from './report-field';
import { ReportTabs } from './report-tabs';
import { TextDraft } from './text-draft';

/**
 * *Noch offen* of a teacher (board YearReportTodo; slice 6B.4; REQ-CUST-ACAD-072; UJ-02.S84, S85): the children of one of her offerings, or of the
 * modules of a subject, each with the field in place; the description of an offering is written once above them. The offering stands in the
 * address, the texts save as they are typed, and the page follows live like a report.
 */
@Component({
  selector: 'sk-yr-open-page',
  imports: [Button, Chip, Icon, LeaveAsk, ReportField, ReportTabs, RouterLink, TextDraft],
  templateUrl: './open.page.html',
  host: { class: 'sk-page' },
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class OpenFieldsPage {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(LearningApi);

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

  constructor() {
    effect(() => {
      this.api.changes();
      this.api.reports();
      this.api.modules();
      untracked(() => void this.load());
    });
  }

  private async load(): Promise<void> {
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

  private readonly holders = new Map<string, FieldHolder>();

  protected holderOf(g: YearReportFieldGroup, c: YearReportFieldChild): FieldHolder {
    const key = `${idOf(g)} ${c.studentId}`;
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
