import json
from pathlib import Path

from robots.app import app

DOC = Path(__file__).parents[2] / "web/public/docs/openapi.json"


def test_every_address_is_described():
    """The addresses of the exchange are compared in exchange/internal/server/docs_test.go."""
    served = {(m, r.path) for r in app.routes for m in r.methods if r.path.startswith("/robots/")}
    paths = json.loads(DOC.read_text())["paths"]
    described = {
        (verb.upper(), p) for p, verbs in paths.items() for verb in verbs if p.startswith("/robots/")
    }
    assert served == described
