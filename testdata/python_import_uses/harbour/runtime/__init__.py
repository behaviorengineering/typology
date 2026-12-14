class Settings:
    name = "harbour"


class Runtime:
    db = None
    clock = 0

    def get(self, key):
        return key


container = Runtime()


def get_container():
    return container
