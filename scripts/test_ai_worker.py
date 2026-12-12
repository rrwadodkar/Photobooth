"""End-to-end test: enqueue AI jobs to the worker and verify Ollama processes them.

The ai-worker consumes the `ai_tasks` Redis queue via RQ and calls process_task
(scene / faces), which now delegates to a vision-capable Ollama model.
This script enqueues real jobs with a real test image and waits for results.
"""
import io
import os
import sys
import time
import uuid

from PIL import Image
from redis import Redis
from rq import Queue

REDIS_HOST = os.getenv("REDIS_HOST", "localhost")
REDIS_PORT = int(os.getenv("REDIS_PORT", "6379"))
QUEUE_NAME = os.getenv("QUEUE_NAME", "ai_tasks")


def make_test_image(path: str, color=(30, 120, 200)) -> str:
    img = Image.new("RGB", (256, 256), color)
    # Draw a simple shape so the vision model has something to describe
    from PIL import ImageDraw
    d = ImageDraw.Draw(img)
    d.rectangle([60, 60, 196, 196], fill=(240, 200, 40))
    d.ellipse([100, 120, 156, 176], fill=(200, 40, 40))
    img.save(path, "PNG")
    return path


def main() -> int:
    conn = Redis(host=REDIS_HOST, port=REDIS_PORT)
    q = Queue(QUEUE_NAME, connection=conn)

    img_path = make_test_image(f"/tmp/e2e_ai_{uuid.uuid4().hex[:6]}.png")
    with open(img_path, "rb") as f:
        image_bytes = f.read()

    # Import the worker's process_task so the job runs in the worker's context.
    # RQ serializes the function by import path; the worker container has it at
    # tasks.worker.process_task. We enqueue a reference the worker can resolve.
    from tasks.worker import process_task  # worker-side module

    results = {}
    failures = 0

    for task_type in ("scene", "faces"):
        job = q.enqueue(process_task, task_type, image_bytes, job_id=f"e2e-{task_type}-{uuid.uuid4().hex[:6]}")
        print(f"Enqueued {task_type} job: {job.id}")
        results[task_type] = job

    # Wait for completion
    deadline = time.time() + 180
    pending = list(results.values())
    while pending and time.time() < deadline:
        pending = [j for j in pending if not j.is_finished and not j.is_failed]
        time.sleep(3)

    ok = True
    for task_type, job in results.items():
        if job.is_failed:
            ok = False
            print(f"  [FAIL] {task_type}: job failed -> {job.exc_info}")
        elif job.is_finished:
            result = job.return_value
            status = "PASS" if result.get("status") == "completed" else "FAIL"
            if status == "FAIL":
                ok = False
            print(f"  [{status}] {task_type}: {result}")
        else:
            ok = False
            print(f"  [FAIL] {task_type}: timed out (still pending)")

    print("\n" + "=" * 50)
    print("AI WORKER E2E:", "PASS" if ok else "FAIL")
    print("=" * 50)
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())