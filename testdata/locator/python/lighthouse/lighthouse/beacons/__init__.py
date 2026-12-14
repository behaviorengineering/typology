from lighthouse.containers import Container


def signal() -> str:
    return Container.foghorn().sound()
