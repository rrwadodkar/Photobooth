import os
from typing import Optional

class LocalStorageClient:
    def __init__(self, base_path: str):
        self.base_path = base_path
        if not os.path.exists(self.base_path):
            os.makedirs(self.base_path, exist_ok=True)

    def get_image(self, relative_path: str) -> Optional[bytes]:
        """
        Read image from local storage.
        relative_path should be relative to base_path.
        """
        full_path = os.path.join(self.base_path, relative_path)
        try:
            if os.path.exists(full_path):
                with open(full_path, "rb") as f:
                    return f.read()
            else:
                print(f"File not found: {full_path}")
                return None
        except Exception as e:
            print(f"Error reading {full_path}: {e}")
            return None

    def exists(self, relative_path: str) -> bool:
        full_path = os.path.join(self.base_path, relative_path)
        return os.path.exists(full_path)
