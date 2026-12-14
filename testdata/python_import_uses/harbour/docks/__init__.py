from __future__ import annotations

from typing import TYPE_CHECKING

from harbour.runtime import Runtime, container

if TYPE_CHECKING:
    from harbour.runtime import Settings


class Dock:
    runtime: Runtime

    def __init__(self, settings: "Settings") -> None:
        self.settings = settings

    def load(self) -> int:
        return self.runtime.clock + len(self.settings.name)


def berth():
    return container.db
