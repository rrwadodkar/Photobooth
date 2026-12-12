"""Minimal producer: enqueue a process_task job into the ai_tasks queue.

Runs inside the ai-worker container (has the code + redis client). Reads the
image path from argv, enqueues 'scene' and 'faces' jobs, waits, prints results.
"""
import sys
import time
import uuid

from redis import Redis
from rq import Queue

from tasks.worker import process_task  # noqa: E402  (worker-side import path)


def main() -> int:
    if len(sys.argv) < 2:
        print("usage: producer.py <image_path>")
        return 2
    img_path = sys.argv[1]
    with open(img_path, "rb") as f:
        image_bytes = f.read()

    conn = Redis(host="redis", port=6379)
    q = Queue("ai_tasks", connection=conn)

    results = {}
    for task_type in ("scene", "faces"):
        job = q.enqueue(
            process_task,
            task_type,
            image_bytes,
            job_id=f"e2e-{task_type}-{uuid.uuid4().hex[:6]}",
        )
        print(f"Enqueued {task_type}: {job.id}")
        results[task_type] = job

    deadline = time.time() + 240
    pending = list(results.values())
    while pending and time.time() < deadline:
        pending = [j for j in pending if not j.is_finished and not j.is_failed]
        time.sleep(3)

    ok = True
    for task_type, job in results.items():
        if job.is_failed:
            ok = False
            print(f"  [FAIL] {task_type}: {job.exc_info}")
        elif job.is_finished:
            res = job.return_value
            status = "PASS" if res.get("status") == "completed" else "FAIL"
            if status == "FAIL":
                ok = False
            print(f"  [{status}] {task_type}: {res}")
        else:
            ok = False
            print(f"  [FAIL] {task_type}: timed out")

    print("\nRESULT:", "PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())