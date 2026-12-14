import { Injectable } from '@nestjs/common';
import { ModuleRef } from '@nestjs/core';
import { Oven } from '../oven/oven.service';

@Injectable()
export class Pantry {
  constructor(private readonly moduleRef: ModuleRef) {}

  warm(): number {
    return this.moduleRef.get(Oven).heat();
  }
}
