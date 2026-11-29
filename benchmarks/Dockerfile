FROM golang:1.26-bookworm

RUN apt-get update && apt-get install -y --no-install-recommends \
    gcc g++ libc6-dev git curl ca-certificates python3 python3-venv python3-pip \
    && rm -rf /var/lib/apt/lists/*

# Install uv to provision Python 3.12 with pinned CPU-only ML wheels
RUN curl -LsSf https://astral.sh/uv/install.sh | sh
ENV PATH="/root/.local/bin:${PATH}"

RUN uv venv --python 3.12 /opt/bench-venv && \
    uv pip install --python /opt/bench-venv/bin/python \
      --index-strategy unsafe-best-match \
      --extra-index-url https://download.pytorch.org/whl/cpu \
      "torch==2.5.1+cpu" \
      "numpy==1.26.4" \
      "transformers==4.46.3" \
      "gliner==0.2.13" \
      "presidio-analyzer==2.2.357" \
      "spacy==3.7.5" \
      "fastapi==0.115.6" \
      "uvicorn==0.32.1" \
      "httpx==0.28.1" \
      "faker==33.1.0" && \
    uv pip install --python /opt/bench-venv/bin/python \
      https://github.com/explosion/spacy-models/releases/download/en_core_web_lg-3.7.1/en_core_web_lg-3.7.1-py3-none-any.whl

WORKDIR /workspace
ENV BENCH_PYTHON=/opt/bench-venv/bin/python
ENV CGO_ENABLED=1

CMD ["/opt/bench-venv/bin/python", "benchmarks/run_benchmarks.py", "--python-ml", "/opt/bench-venv/bin/python"]
