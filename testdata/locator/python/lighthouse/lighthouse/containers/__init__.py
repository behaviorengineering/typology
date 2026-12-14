from dependency_injector import containers, providers

from lighthouse.lamps import Foghorn, Lamp


class Container(containers.DeclarativeContainer):
    lamp = providers.Singleton(Lamp)
    foghorn = providers.Factory(Foghorn)
