#!/usr/bin/env python3
"""Mock faceextract-compatible extractor for development/testing.

Returns a schema_version=1 manifest with one deterministic face based on the
input filename. Supports the backend invocation shape:
mock-extractor.py <image_path> --manifest - --format json --quiet
"""

import hashlib
import json
import sys
from pathlib import Path


def main():
    if len(sys.argv) < 2:
        print("Usage: mock-extractor.py <image_path> [--manifest -] [--format json]", file=sys.stderr)
        sys.exit(1)

    image_path = sys.argv[1]
    filename = Path(image_path).name

    # Deterministic 512-dim embedding from filename hash.
    h = hashlib.sha256(filename.encode()).digest()
    embedding = []
    for i in range(512):
        val = (h[i % len(h)] + i) % 200 - 100  # range [-100, 100]
        embedding.append(float(val) / 100.0)

    image = {
        "source": image_path,
        "status": "ok",
        "image_size": [640, 480],
        "model": "mock",
        "model_pack": "mock",
        "detector": "mock-detector",
        "embedder": "mock-embedder",
        "embedding_dim": 512,
        "insightface_version": "mock",
        "face_count": 1,
        "faces": [
            {
                "bbox": [100.0, 100.0, 300.0, 350.0],
                "det_score": 0.95,
                "landmarks": [[140.0, 180.0], [240.0, 180.0], [190.0, 230.0], [155.0, 290.0], [225.0, 290.0]],
                "face_size_px": 250,
                "embedding": embedding,
                "embedding_dim": 512,
                "norm": "l2",
            }
        ],
    }

    result = {
        "schema_version": 1,
        "image_count": 1,
        "ok_count": 1,
        "failed_count": 0,
        "total_faces": 1,
        "images": [image],
    }

    print(json.dumps(result))


if __name__ == "__main__":
    main()
