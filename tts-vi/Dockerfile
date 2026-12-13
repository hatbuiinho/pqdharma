FROM python:3.11-slim
ENV PYTHONUNBUFFERED=1 HF_HOME=/models/huggingface NUMBA_CACHE_DIR=/models/numba OMP_NUM_THREADS=3 OPENBLAS_NUM_THREADS=1 TOKENIZERS_PARALLELISM=false HF_HUB_DISABLE_XET=1
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg libgomp1 espeak-ng && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY requirements.txt .
RUN pip install --no-cache-dir -r requirements.txt
RUN useradd -u 10001 -m worker && mkdir -p /models && chown worker:worker /models
COPY server.py .
USER worker
CMD ["python", "server.py"]
