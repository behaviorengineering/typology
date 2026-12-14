from fastapi import FastAPI

from teahouse.routes import router

app = FastAPI()
app.include_router(router)
