// SPDX-License-Identifier: Apache-2.0

// BrokerError carries a refused broker request's structured error code, HTTP status, and message.
export class BrokerError extends Error {
  constructor(
    public readonly code: string,
    public readonly status: number,
    message: string,
  ) {
    super(message);
  }
}
