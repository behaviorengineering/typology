from lighthouse import keepers
from lighthouse.containers import Container


def main() -> None:
    container = Container()
    container.wire(modules=[keepers])
    keepers.tend()


if __name__ == "__main__":
    main()
