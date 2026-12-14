from typing import TYPE_CHECKING

from greenhouse.runtime import container

if TYPE_CHECKING:
    from greenhouse.runtime import GreenhouseRuntime


def fill(runtime: "GreenhouseRuntime") -> int:
    return runtime.store.plants + container.get("pots")
