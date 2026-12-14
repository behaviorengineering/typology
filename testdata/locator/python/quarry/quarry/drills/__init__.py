import punq

from quarry.stones import Drill


def dig(registry: punq.Container) -> Drill:
    return registry.resolve(Drill)
