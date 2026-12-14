from greenhouse.runtime import container


def seed() -> int:
    return container.get("store").plants
