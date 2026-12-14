import { container } from '../runtime';
import type { Store } from '../store';

export function pick(): number {
  return container.get<Store>('store').apples;
}
