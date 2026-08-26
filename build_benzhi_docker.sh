#!/bin/bash
set -euo pipefail

IMAGE_NAME=${1:-pharma-cold-chain-custody}
DOCKER_PLATFORM=${2:-linux/amd64}
BUILDX_BUILDER=${BUILDX_BUILDER:-default}
GO_BASE_IMAGE=${GO_BASE_IMAGE:-}
GO_IMAGE_PREFIX="${GO_PIPELINE_DOCKER_GOLANG_IMAGE_PREFIX:-docker.1ms.run/library}"
if [[ -z "$GO_BASE_IMAGE" && -n "$GO_IMAGE_PREFIX" ]]; then
  GO_BASE_IMAGE="${GO_IMAGE_PREFIX%/}/golang:1.25.6"
fi
GO_BASE_IMAGE=${GO_BASE_IMAGE:-golang:1.25.6}
TARGETOS=${DOCKER_PLATFORM%%/*}
TARGETARCH=${DOCKER_PLATFORM#*/}

if docker buildx version >/dev/null 2>&1; then
  docker buildx build --builder "$BUILDX_BUILDER" --load --progress plain --platform "$DOCKER_PLATFORM" --build-arg "GO_BASE_IMAGE=$GO_BASE_IMAGE" --build-arg "TARGETOS=$TARGETOS" --build-arg "TARGETARCH=$TARGETARCH" -f benzhi.Dockerfile -t "$IMAGE_NAME:latest" .
else
  docker build --platform "$DOCKER_PLATFORM" --build-arg "GO_BASE_IMAGE=$GO_BASE_IMAGE" --build-arg "TARGETOS=$TARGETOS" --build-arg "TARGETARCH=$TARGETARCH" -f benzhi.Dockerfile -t "$IMAGE_NAME:latest" .
fi

echo ""
echo "Docker image '$IMAGE_NAME:latest' built successfully."
echo ""
echo "Next step: docker run --rm -it $IMAGE_NAME:latest"
