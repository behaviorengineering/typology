import { Module } from '@nestjs/common';
import { Oven } from '../oven/oven.service';
import { Pantry } from '../pantry/pantry.service';
import { TablesModule } from '../tables/tables.module';

@Module({
  imports: [TablesModule],
  providers: [Oven, Pantry],
})
export class KitchenModule {}
