import { OrchardRuntime, container } from '../runtime';

export function fill(runtime: OrchardRuntime): number {
  return runtime.store.apples + container.get<number>('crates');
}
