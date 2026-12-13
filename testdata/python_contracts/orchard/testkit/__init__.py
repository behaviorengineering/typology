import pytest

from orchard.pickers import Picker


@pytest.fixture
def picker_fixture() -> Picker:
    return Picker()
