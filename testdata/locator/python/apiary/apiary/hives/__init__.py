from injector import inject, singleton


@singleton
class Hive:
    @inject
    def __init__(self, frames: int) -> None:
        self.frames = frames
