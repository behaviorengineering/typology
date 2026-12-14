from fastapi import APIRouter, Depends

from teahouse.pots import Pot, get_pot

router = APIRouter()


@router.get("/pour")
def pour(pot: Pot = Depends(get_pot)) -> str:
    return pot.pour()
