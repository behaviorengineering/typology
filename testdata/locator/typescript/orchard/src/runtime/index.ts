import { Clock } from '../clock';
import { Store } from '../store';

export class OrchardRuntime {
  readonly store = new Store();
  readonly clock = new Clock();
  private readonly entries = new Map<string, unknown>();

  register(token: string, value: unknown): void {
    this.entries.set(token, value);
  }

  get<T>(token: string): T {
    return this.entries.get(token) as T;
  }
}

export const RUNTIME_VERSION = '1';

let current: OrchardRuntime | undefined;

export const container = new OrchardRuntime();

export function createContainer(): OrchardRuntime {
  current = new OrchardRuntime();
  return current;
}

export function currentRuntime(): OrchardRuntime {
  return current!;
}

export const pass = (runtime: OrchardRuntime): OrchardRuntime => {
  const current = runtime;
  return current;
};
