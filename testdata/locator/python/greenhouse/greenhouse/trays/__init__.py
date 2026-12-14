from greenhouse.runtime import GreenhouseRuntime


class Trays:
    def __init__(self, runtime: GreenhouseRuntime) -> None:
        self.runtime = runtime

    def count(self) -> int:
        return self.runtime.store.plants + self.runtime.clock.now()
