"""Queue-path test: enqueue scene/faces jobs, wait, fetch results via RQ."""
import sys
import time
import uuid

from redis import Redis
from rq import Queue

sys.path.insert(0, "/app")
from tasks.worker import process_task  # noqa: E402


def main() -> int:
    with open("/tmp/e2e_test.png", "rb") as f:
        image_bytes = f.read()

    conn = Redis(host="redis", port=6379)
    q = Queue("ai_tasks", connection=conn)

    jobs = {}
    for task_type in ("scene", "faces"):
        job = q.enqueue(
            process_task, task_type, image_bytes,
            job_id=f"e2e2-{task_type}-{uuid.uuid4().hex[:6]}",
        )
        jobs[task_type] = job
        print(f"Enqueued {task_type}: {job.id}")

    deadline = time.time() + 240
    pending = list(jobs.values())
    while pending and time.time() < deadline:
        pending = [j for j in pending if not (j.is_finished or j.is_failed)]
        time.sleep(3)

    ok = True
    for task_type, job in jobs.items():
        if job.is_failed:
            ok = False
            print(f"  [FAIL] {task_type}: {job.exc_info}")
        elif job.is_finished:
            res = job.return_value
            if callable(res):
                res = res()
            good = isinstance(res, dict) and res.get("status") == "completed"
            ok = ok and good
            print(f"  [{'PASS' if good else 'FAIL'}] {task_type}: {res}")
        else:
            ok = False
            print(f"  [FAIL] {task_type}: timed out")

    print("\nQUEUE RESULT:", "PASS" if ok else "FAIL")
    return 0 if ok else 1


if __name__ == "__main__":
    sys.exit(main())