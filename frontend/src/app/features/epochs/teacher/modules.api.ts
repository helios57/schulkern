import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { SettingsServiceDefinition, Subject } from '../../../../gen/schulkern/core/v1/settings';
import { Module, ModuleFields, ModuleServiceDefinition } from '../../../../gen/schulkern/epochs/v1/modules';

/**
 * The module catalog (ModuleService, slice 2A.2) for the pages Modules and ModuleEdit, and the school's
 * subjects from the settings that every signed-in person reads (the form's choice of subject).
 */
@Injectable()
export class ModulesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = ModuleServiceDefinition;
  private readonly settings = SettingsServiceDefinition;

  async mine(): Promise<Module[]> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.listMyModules, {}));
    return answer.modules;
  }

  async all(): Promise<Module[]> {
    const answer = await firstValueFrom(this.transport.request(this.service, this.service.methods.listAllModules, {}));
    return answer.modules;
  }

  async get(moduleId: string): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.getModule, { moduleId }),
    );
    return answer.module;
  }

  /** The school's subjects, in the settings' order. */
  async subjects(): Promise<Subject[]> {
    const answer = await firstValueFrom(
      this.transport.request(this.settings, this.settings.methods.getSchoolSettings, {}),
    );
    return answer.settings?.subjects ?? [];
  }

  async create(idempotencyKey: string, fields: ModuleFields): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.createModule, { idempotencyKey, fields }),
    );
    return answer.module;
  }

  async update(idempotencyKey: string, moduleId: string, fields: ModuleFields): Promise<Module | undefined> {
    const answer = await firstValueFrom(
      this.transport.request(this.service, this.service.methods.updateModule, { idempotencyKey, moduleId, fields }),
    );
    return answer.module;
  }
}
