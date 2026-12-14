import { Controller, Get, NotFoundException } from '@nestjs/common';

@Controller('menu')
export class MenuController {
  @Get()
  list(): string[] {
    throw new NotFoundException();
  }
}
