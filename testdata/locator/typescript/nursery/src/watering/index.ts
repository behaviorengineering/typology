import { Container } from 'inversify';
import { Soil } from '../soil';
import { TYPES } from '../types';

export function water(container: Container): number {
  container.rebind<Soil>(TYPES.Soil).to(Soil);
  container.bind<number>('litres').toConstantValue(2);
  return container.get<number>('litres');
}
