from injector import Injector, inject

from apiary.hives import Hive


class Keeper:
    @inject
    def __init__(self, injector: Injector) -> None:
        self._injector = injector

    def inspect(self) -> Hive:
        return self._injector.get(Hive)
