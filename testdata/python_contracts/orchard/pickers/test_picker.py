import pytest

from orchard.testkit import picker_fixture


def test_pick(picker_fixture):
    assert picker_fixture.pick() is not None
