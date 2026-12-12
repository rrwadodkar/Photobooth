# --- Lightweight AI worker: multi-backend vision + OpenCV/ffmpeg memory video rendering ---
FROM python:3.11-slim

WORKDIR /app

# Install ffmpeg for browser-playable H.264 memory highlight videos
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg && rm -rf /var/lib/apt/lists/*

# Copy requirements and install Python deps
COPY ai_worker/requirements.txt .

RUN pip install --no-cache-dir -r requirements.txt

# Copy application code
COPY ai_worker/ .

# Drop root privileges inside worker container
RUN addgroup --system worker && adduser --system --ingroup worker worker && chown -R worker:worker /app
USER worker

# Default inference provider configuration (override via env / docker-compose)
ENV INFERENCE_PROVIDER=ollama
ENV OLLAMA_HOST=http://host.docker.internal:11434
ENV OLLAMA_MODEL=llava:7b

CMD ["python", "main.py"]
