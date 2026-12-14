from __future__ import annotations

from typing import TYPE_CHECKING

if TYPE_CHECKING:
    from greenhouse.runtime import GreenhouseRuntime


def open_vents(runtime: GreenhouseRuntime) -> None:
    print(runtime.clock)
