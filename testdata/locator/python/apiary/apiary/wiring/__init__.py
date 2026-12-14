from injector import Binder, Module, provider

from apiary.hives import Hive


class ApiaryModule(Module):
    def configure(self, binder: Binder) -> None:
        binder.bind(Hive, to=Hive(frames=10))

    @provider
    def frames(self) -> int:
        return 10
