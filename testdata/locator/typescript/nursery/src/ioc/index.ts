import { Container } from 'inversify';
import { Seed } from '../seeds';
import { Soil } from '../soil';
import { TYPES } from '../types';

export function buildContainer(): Container {
  const container = new Container();
  container.bind<Soil>(TYPES.Soil).to(Soil);
  container.bind<Seed>(TYPES.Seed).to(Seed);
  return container;
}
