from dependency_injector.wiring import Provide, inject

from lighthouse.containers import Container
from lighthouse.lamps import Lamp


@inject
def tend(lamp: Lamp = Provide[Container.lamp]) -> str:
    return lamp.shine()
