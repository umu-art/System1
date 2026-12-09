FROM alpine:3.21
WORKDIR /application

COPY /modules/tools/bin/s1-material-collector .

USER 65534:65534
ENTRYPOINT \
  if [ -z "${GOMEMLIMIT:-}" ] && [ -n "${K8S_MEM_LIMIT:-}" ]; then \
    export GOMEMLIMIT=$((K8S_MEM_LIMIT / 100 * 80)); \
  fi; \
  exec ./s1-material-collector
