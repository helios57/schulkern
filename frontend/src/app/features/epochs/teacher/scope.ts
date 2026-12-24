import { ChangeDetectionStrategy, Component, computed, inject, input, output, signal } from '@angular/core';
import { Level, Site } from '../../../../gen/schulkern/core/v1/settings';
import { CatalogScope } from '../../../../gen/schulkern/epochs/v1/modules';
import { I18n } from '../../../core/i18n/i18n';
import { value } from '../../../core/people/labels';
import { Field, Input } from '../../../ui/field';
import { EpochsApi } from '../epochs.api';
import { ModulesApi } from './modules.api';

/**
 * The choice *Stufe* and *Standort* of *Alle Module der Schule* and the offerings of an epoch (slice 2E.8; REQ-CUST-ACAD-049;
 * boards Modules and Catalog; UJ-16.S43, S44): a level of the school and a site, each also *Alle*. The server keeps the choice
 * per person; saving it answers with the scope in force and the page loads its list again. A level or a site is offered from
 * two on, so a school with one site shows no site choice. Without a scope (the secretary) nothing is drawn.
 */
@Component({
  selector: 'sk-catalog-scope',
  imports: [Field, Input],
  templateUrl: './scope.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
})
export class CatalogScopeBar {
  protected readonly i18n = inject(I18n);
  private readonly api = inject(EpochsApi);
  private readonly modules = inject(ModulesApi);

  /** The scope the list answered with; unset for a person without one. */
  readonly scope = input<CatalogScope | undefined>();
  /** Another level or site was chosen; the answer follows with `saved`. */
  readonly chosen = output<void>();
  /** The scope the server saved: the page reads its list again. */
  readonly saved = output<CatalogScope>();

  protected readonly value = value;
  protected readonly levels = signal<readonly Level[]>([]);
  protected readonly sites = signal<readonly Site[]>([]);
  protected readonly busy = signal(false);
  protected readonly failed = signal(false);
  protected readonly showLevels = computed(() => this.levels().length > 1);
  protected readonly showSites = computed(() => this.sites().length > 1);
  /** The level or site that follows from her class, until she chooses (a hint, not a state). */
  protected readonly fromClass = computed(() => {
    const s = this.scope();
    return !!s && !s.chosen && (s.levelId !== '' || s.siteId !== '');
  });

  constructor() {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      const settings = await this.modules.schoolSettings();
      this.levels.set(settings?.levels ?? []);
      this.sites.set(settings?.sites ?? []);
    } catch (error) {
      console.warn('the levels and sites did not load', error);
    }
  }

  protected pickLevel(levelId: string): Promise<void> {
    return this.save(levelId, this.scope()?.siteId ?? '');
  }

  protected pickSite(siteId: string): Promise<void> {
    return this.save(this.scope()?.levelId ?? '', siteId);
  }

  private async save(levelId: string, siteId: string): Promise<void> {
    this.chosen.emit();
    this.busy.set(true);
    this.failed.set(false);
    try {
      const answer = await this.api.setCatalogScope(crypto.randomUUID(), levelId, siteId);
      if (answer.scope) this.saved.emit(answer.scope);
    } catch (error) {
      console.warn('the level and site did not save', error);
      this.failed.set(true);
    } finally {
      this.busy.set(false);
    }
  }
}
