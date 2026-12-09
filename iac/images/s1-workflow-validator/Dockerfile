FROM alpine:3.21
WORKDIR /application

COPY /modules/scenario/bin/s1-workflow-validator .
COPY /api/src/workflow-blocks.schema.yaml .
ENV WORKFLOW_CATALOG_PATH=/application/workflow-blocks.schema.yaml

EXPOSE 8080
USER 65534:65534

ENTRYPOINT \
  if [ -z "${GOMEMLIMIT:-}" ] && [ -n "${K8S_MEM_LIMIT:-}" ]; then \
    export GOMEMLIMIT=$((K8S_MEM_LIMIT / 100 * 80)); \
  fi; \
  exec ./s1-workflow-validator
