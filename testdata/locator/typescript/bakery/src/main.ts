import 'reflect-metadata';
import { container } from 'tsyringe';
import { loaf } from './loaves';

function main(): void {
  container.register('Flour', { useValue: 'rye' });
  loaf();
}

main();
