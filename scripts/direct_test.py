import sys
sys.path.insert(0, "/app")
from core.models import ModelManager

with open("/tmp/e2e_test.png", "rb") as f:
    img = f.read()

mgr = ModelManager()
print("=== SCENE ===")
print(mgr.get_scene_description(img))
print("\n=== FACES ===")
print(mgr.get_faces(img))