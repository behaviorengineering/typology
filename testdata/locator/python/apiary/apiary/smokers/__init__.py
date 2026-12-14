import injector

from apiary.hives import Hive


def calm(inj: injector.Injector) -> Hive:
    return inj.get(Hive)
