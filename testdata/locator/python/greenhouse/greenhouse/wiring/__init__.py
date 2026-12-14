from greenhouse.runtime import container


def wire() -> None:
    container.register("ladder", {})
    container.get("ladder")
