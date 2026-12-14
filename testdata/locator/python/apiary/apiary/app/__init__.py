from injector import Injector

from apiary.keepers import Keeper
from apiary.wiring import ApiaryModule


def main() -> None:
    injector = Injector([ApiaryModule()])
    injector.get(Keeper).inspect()


if __name__ == "__main__":
    main()
