import uvicorn

from greenhouse.kiosk import app

uvicorn.run(app, port=8081)
