from greenhouse.clock import Clock
from greenhouse.store import Store


class GreenhouseRuntime:
    def __init__(self) -> None:
        self.store = Store()
        self.clock = Clock()
        self._entries = {}

    def register(self, token, value) -> None:
        self._entries[token] = value

    def get(self, token):
        return self._entries[token]


RUNTIME_VERSION = "1"

container = GreenhouseRuntime()

_current = None


def create_container() -> GreenhouseRuntime:
    global _current
    _current = GreenhouseRuntime()
    return _current


def current_runtime() -> GreenhouseRuntime:
    return _current


def passthrough(runtime: GreenhouseRuntime) -> GreenhouseRuntime:
    _current = runtime
    return _current
