import { container, type Settings } from '../runtime/container';
import type { Clock } from '../runtime/clock';

export function water(settings: Settings, clock: Clock): string {
  return container.get<string>(settings.name) + String(container.db) + clock.now();
}
