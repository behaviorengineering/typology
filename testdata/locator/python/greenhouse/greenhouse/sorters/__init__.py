from greenhouse import runtime


def sort() -> int:
    return runtime.current_runtime().clock.now()
