import { Injectable } from '@angular/core';
import { firstValueFrom } from 'rxjs';
import {
  BusRouteServiceDefinition,
  ListBusRidersResponse,
  ListBusRoutesResponse,
  RemoveBusRouteRequest,
  RemoveBusRouteResponse,
  SaveBusRouteRequest,
  SaveBusRouteResponse,
  SetStudentRidesRequest,
  SetStudentRidesResponse,
} from '../../../gen/schulkern/bus/v1/routes';
import { LiveApi } from '../../core/rpc/live-api';

/** The lines of the school bus and who rides when (BusRouteService, slice 6C.0; boards BusRoutes and BusRiders). */
@Injectable()
export class BusApi extends LiveApi {
  private readonly service = BusRouteServiceDefinition;

  constructor() {
    super('schulkern.bus.v1.BusPlanChanged');
  }

  routes(): Promise<ListBusRoutesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listBusRoutes, {}));
  }

  save(request: SaveBusRouteRequest): Promise<SaveBusRouteResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.saveBusRoute, request));
  }

  remove(request: RemoveBusRouteRequest): Promise<RemoveBusRouteResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.removeBusRoute, request));
  }

  riders(): Promise<ListBusRidersResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.listBusRiders, { routeId: '' }));
  }

  setRides(request: Partial<SetStudentRidesRequest>): Promise<SetStudentRidesResponse> {
    return firstValueFrom(this.transport.request(this.service, this.service.methods.setStudentRides, request));
  }
}
