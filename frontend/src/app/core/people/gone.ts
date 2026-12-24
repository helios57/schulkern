import { GrpcError, GrpcStatus } from 'nggorpc';

/**
 * Whether the page of a person has to close: she is not there any more, or not for whoever has it open (a right that ended, a pickup restriction that
 * was recorded meanwhile, REQ-CUST-SAFE-012). Any other failure, such as a lost connection, leaves what the page shows.
 */
export const isGone = (error: unknown): boolean =>
  error instanceof GrpcError && (error.code === GrpcStatus.PERMISSION_DENIED || error.code === GrpcStatus.NOT_FOUND);
