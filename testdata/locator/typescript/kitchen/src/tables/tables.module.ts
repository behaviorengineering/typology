import { Module } from '@nestjs/common';
import { MenuController } from '../menu/menu.controller';

@Module({
  controllers: [MenuController],
})
export class TablesModule {}
