import { Runtime, Season, container } from '../runtime/container';
import * as rt from '../runtime';

export type Handle = typeof container;

export class Sprinkler {
  constructor(private readonly runtime: Runtime) {}

  run(): unknown {
    return this.runtime.clock;
  }
}

export function spray(r: rt.Runtime): unknown {
  return r.db;
}

export function plan(season: Season.Spring): string {
  return season;
}
