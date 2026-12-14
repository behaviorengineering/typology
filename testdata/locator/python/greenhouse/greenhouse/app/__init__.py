from greenhouse.runtime import create_container


def main() -> None:
    runtime = create_container()
    runtime.register("ladder", {})


if __name__ == "__main__":
    main()
