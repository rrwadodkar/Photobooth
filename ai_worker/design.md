# AI Worker Technical Design

## Overview
The AI Worker is a Python-based microservice responsible for processing images uploaded to the 'OpenPhoto' platform. It performs two primary types of inference:
1. **Face Recognition**: Identifying individuals using InsightFace.
2. **Scene/Object Recognition**: Describing content and identifying objects using OpenAI's CLIP.

## Architecture
- **Task Queue**: Redis (using `rq` or `Celery`).
- **Storage**: MinIO (retrieving images via S3-compatible API).
- **Database**: PostgreSQL (results updated via internal API calls or direct DB access for high throughput).
- **Search**: Meilisearch (updated via API to ensure searchability of AI tags).

## Workflow
1. **Ingestion**: The Backend API pushes a message to the Redis queue containing the `image_id` and `storage_path`.
2. **Consumption**: The AI Worker pulls the task.
3. **Processing**:
    - Worker downloads the image from MinIO.
    - Worker runs InsightFace to detect and verify faces.
    - Worker runs CLIP to generate a scene description and object list.
4. **Persistence**: Worker sends the metadata (face IDs, labels, confidence scores) back to the Backend API.
5. **Completion**: Task status is updated to `completed`.

## Tech Stack
- **Language**: Python 3.10+
- **ML Frameworks**: PyTorch, ONNX Runtime
- **Models**:
    - **CLIP**: `openai/clip-vit-base-patch32`
    - **InsightFace**: `buffalo_l` model pack
- **Queue**: Redis
- **Library**: `boto3` (MinIO client), `rq` (Task Queue)
