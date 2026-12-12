"""AI worker consumer.

Listens on dedicated Redis lists so slow Ollama vision jobs ("ai_tasks:scene")
and highlight video rendering ("ai_tasks:video") never block fast OpenCV face
detection ("ai_tasks:faces"), while also consuming the legacy "ai_tasks" list.
"""
import base64
import json
import os
import threading

import redis

from tasks.worker import process_task

REDIS_HOST = os.getenv("REDIS_HOST", "localhost")
REDIS_PORT = int(os.getenv("REDIS_PORT", 6379))
FACES_QUEUE_KEY = os.getenv("FACES_QUEUE_KEY", "ai_tasks:faces")
SCENE_QUEUE_KEY = os.getenv("SCENE_QUEUE_KEY", "ai_tasks:scene")
VIDEO_QUEUE_KEY = os.getenv("VIDEO_QUEUE_KEY", "ai_tasks:video")
LEGACY_QUEUE_KEY = os.getenv("QUEUE_KEY", "ai_tasks")
RESULT_PREFIX = os.getenv("RESULT_PREFIX", "ai:result:")
RESULT_TTL_SECONDS = int(os.getenv("RESULT_TTL_SECONDS", 600))


def consume_queues(name: str, queues: list[str]) -> None:
    client = redis.Redis(host=REDIS_HOST, port=REDIS_PORT, decode_responses=True)
    print(f"AI worker [{name}] listening on {queues}...", flush=True)

    while True:
        try:
            item = client.brpop(queues, timeout=5)
        except redis.RedisError as exc:
            print(f"[{name}] Redis error, retrying: {exc}", flush=True)
            continue
        if not item:
            continue

        _key, raw = item
        try:
            job = json.loads(raw)
            job_id = job["job_id"]
            task_type = job["task_type"]
            image_bytes = base64.b64decode(job["image_b64"]) if job.get("image_b64") else b""
            images = [base64.b64decode(b) for b in (job.get("images_b64") or []) if b]
        except (ValueError, KeyError, TypeError) as exc:
            print(f"[{name}] Malformed job, skipping: {exc}", flush=True)
            continue

        try:
            result = process_task(
                task_type,
                image_bytes,
                provider=job.get("provider"),
                model=job.get("model"),
                config=job.get("config"),
                images=images,
                video_options=job.get("video_options"),
            )
        except Exception as exc:  # never let one bad job kill the loop
            result = {"status": "error", "message": str(exc)}

        try:
            client.setex(f"{RESULT_PREFIX}{job_id}", RESULT_TTL_SECONDS, json.dumps(result))
            print(f"[{name}] Done {job_id} ({task_type}): {result.get('status')}", flush=True)
        except redis.RedisError as exc:
            print(f"[{name}] Failed to store result {job_id}: {exc}", flush=True)


def main() -> None:
    faces_thread = threading.Thread(
        target=consume_queues,
        args=("faces", [FACES_QUEUE_KEY, LEGACY_QUEUE_KEY]),
        daemon=True,
    )
    video_thread = threading.Thread(
        target=consume_queues,
        args=("video", [VIDEO_QUEUE_KEY]),
        daemon=True,
    )
    faces_thread.start()
    video_thread.start()
    consume_queues("scene", [SCENE_QUEUE_KEY, LEGACY_QUEUE_KEY])


if __name__ == "__main__":
    main()
