FROM python:3.15-alpine
COPY --from=ghcr.io/astral-sh/uv:0.9 /uv /bin/uv
ENV UV_COMPILE_BYTECODE=1 UV_LINK_MODE=copy PYTHONUNBUFFERED=1 PATH=/src/.venv/bin:$PATH
WORKDIR /src
COPY pyproject.toml uv.lock ./
RUN uv sync --frozen --no-dev --no-install-project
COPY robots robots
RUN adduser -D -u 10001 app && mkdir /data && chown app /data
USER app
CMD ["uvicorn", "robots.app:app", "--host", "0.0.0.0", "--port", "8000", "--no-access-log"]
