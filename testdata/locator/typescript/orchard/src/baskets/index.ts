import type { OrchardRuntime } from '../runtime';

export class Baskets {
  constructor(private readonly runtime: OrchardRuntime) {}

  count(): number {
    return this.runtime.store.apples + this.runtime.clock.now();
  }
}
