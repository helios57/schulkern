import { Injectable, inject } from '@angular/core';
import { NG_GO_RPC_CLIENT } from 'nggorpc';
import { firstValueFrom } from 'rxjs';
import { DeviceServiceDefinition, ListDevicesResponse } from '../../../gen/schulkern/account/v1/devices';
import { StepUp } from '../auth/step-up';

/** The shared tablets of the school (DeviceService, slice 3A.5; board Devices). Pairing asks for the second factor. */
@Injectable()
export class DevicesApi {
  private readonly transport = inject(NG_GO_RPC_CLIENT).createTransport();
  private readonly service = DeviceServiceDefinition;
  private readonly stepUp = inject(StepUp);

  list(): Promise<ListDevicesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listDevices, {}));
  }

  async pair(code: string, name: string, scope: string): Promise<ListDevicesResponse> {
    const send = () =>
      firstValueFrom(this.transport.request(this.service, this.service.methods.pairDevice, { code, name, scope }));
    return (await this.stepUp.run(send, 'devices.stepUp')).list!;
  }

  async revoke(id: string): Promise<ListDevicesResponse> {
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.revokeDevice, { id })))
      .list!;
  }

  async days(days: number, personMinutes: number): Promise<ListDevicesResponse> {
    const request = { days, personMinutes };
    return (await firstValueFrom(this.transport.request(this.service, this.service.methods.setDeviceDays, request)))
      .list!;
  }
}
