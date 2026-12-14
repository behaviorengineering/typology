import { inject, injectable } from 'inversify';
import { Soil } from '../soil';
import { TYPES } from '../types';

@injectable()
export class Seed {
  constructor(@inject(TYPES.Soil) private readonly soil: Soil) {}

  sow(): number {
    return this.soil.depth;
  }
}
