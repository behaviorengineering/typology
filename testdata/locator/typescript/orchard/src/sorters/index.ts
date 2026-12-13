import { currentRuntime } from '../runtime';

export function sort(): number {
  return currentRuntime().clock.now();
}
