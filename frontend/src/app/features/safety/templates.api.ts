import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  BroadcastTemplate,
  BroadcastTemplateServiceDefinition,
  ListBroadcastTemplatesResponse,
  RemoveBroadcastTemplateResponse,
  SaveBroadcastTemplateResponse,
} from '../../../gen/schulkern/safety/v1/templates';
import { LiveApi } from '../../core/rpc/live-api';

/** The prepared urgent messages (BroadcastTemplateService, slice 6C.0; board BroadcastTemplates). */
@Injectable()
export class TemplatesApi extends LiveApi {
  private readonly service = BroadcastTemplateServiceDefinition;

  constructor() {
    super('schulkern.safety.v1.BroadcastTemplatesChanged');
  }

  list(): Promise<ListBroadcastTemplatesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listBroadcastTemplates, {}));
  }

  save(idempotencyKey: string, template: BroadcastTemplate): Promise<SaveBroadcastTemplateResponse> {
    const request = { idempotencyKey, template };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.saveBroadcastTemplate, request));
  }

  remove(idempotencyKey: string, template: BroadcastTemplate): Promise<RemoveBroadcastTemplateResponse> {
    const request = { idempotencyKey, templateId: template.id, version: template.version };
    return firstValueFrom(this.transport.request(this.service, this.service.methods.removeBroadcastTemplate, request));
  }
}
